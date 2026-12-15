package ocr

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf16"

	"wenshu/internal/ort"
)

const (
	detectionMeanR = 0.485
	detectionMeanG = 0.456
	detectionMeanB = 0.406
	detectionStdR  = 0.229
	detectionStdG  = 0.224
	detectionStdB  = 0.225

	minimumAreaThreshold = 20
	paddingVertical      = 0.4
	paddingHorizontal    = 0.6

	recognitionImageHeight = 48
	recognitionBatchSize   = 6
	maxCropSourceSide      = 2000
	maxBoxStretch          = 4
	maxMergedWidth         = 16384
)

// LineBox is a detected text box in source image pixels.
type LineBox struct {
	X      float64
	Y      float64
	Width  float64
	Height float64
}

// Line is one recognized text line.
type Line struct {
	Text       string
	Confidence float64
	Box        LineBox
}

// Result is the output of one page recognition.
type Result struct {
	Text  string
	Lines []Line
	Ms    int64
}

type box struct {
	X, Y, W, H int
}

func (b box) rect() (x0, y0, x1, y1 int) {
	return b.X, b.Y, b.X + b.W, b.Y + b.H
}

// Engine holds ONNX Runtime sessions for one model triplet. It is not safe
// for concurrent Recognize calls; the manager serializes jobs.
type Engine struct {
	lib  *ort.Library
	det  *ort.Session
	rec  *ort.Session
	dict []string

	recDynamicBatch bool
}

// ModelFiles locates the detection/recognition models and dictionary. A
// non-nil byte slice takes precedence over the matching path, which lets the
// bundled tiny model load straight from the embedded filesystem.
type ModelFiles struct {
	DetPath, RecPath, DictPath    string
	DetBytes, RecBytes, DictBytes []byte
}

// Open loads the runtime DLL and both model files.
func Open(dllPath string, files ModelFiles) (*Engine, error) {
	lib, err := ort.Load(dllPath)
	if err != nil {
		return nil, err
	}
	closeAll := func() {
		_ = lib.Close()
	}
	newSession := func(data []byte, path string) (*ort.Session, error) {
		if len(data) > 0 {
			return lib.NewSessionFromBytes(data, ort.SessionOptions{})
		}
		return lib.NewSession(path, ort.SessionOptions{ORTFormat: isORTModel(path)})
	}
	det, err := newSession(files.DetBytes, files.DetPath)
	if err != nil {
		closeAll()
		return nil, fmt.Errorf("无法加载检测模型：%v", err)
	}
	rec, err := newSession(files.RecBytes, files.RecPath)
	if err != nil {
		_ = det.Close()
		closeAll()
		return nil, fmt.Errorf("无法加载识别模型：%v", err)
	}
	raw := files.DictBytes
	if len(raw) == 0 {
		raw, err = os.ReadFile(files.DictPath)
	}
	if err != nil {
		_ = det.Close()
		_ = rec.Close()
		closeAll()
		return nil, fmt.Errorf("无法读取识别字典：%v", err)
	}
	dict := parseDictionary(string(raw))
	if len(dict) == 0 {
		_ = det.Close()
		_ = rec.Close()
		_ = lib.Close()
		return nil, errors.New("识别字典为空")
	}
	e := &Engine{lib: lib, det: det, rec: rec, dict: dict}
	if len(rec.InputShape) > 0 {
		e.recDynamicBatch = rec.InputShape[0] < 0
	}
	return e, nil
}

func isORTModel(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".ort")
}

// Close releases both sessions and unloads ONNX Runtime.
func (e *Engine) Close() error {
	if e == nil {
		return nil
	}
	if e.det != nil {
		_ = e.det.Close()
		e.det = nil
	}
	if e.rec != nil {
		_ = e.rec.Close()
		e.rec = nil
	}
	if e.lib != nil {
		_ = e.lib.Close()
		e.lib = nil
	}
	return nil
}

func resolveMaxSideLength(longestSide int) int {
	v := int(math.Round(float64(longestSide)*0.75/32.0)) * 32
	if v < 960 {
		v = 960
	}
	if v > 1920 {
		v = 1920
	}
	return v
}

func calculateResizeDimensions(originalWidth, originalHeight, maxSideLength int) (width, height int, ratio float64) {
	resizeW, resizeH := originalWidth, originalHeight
	ratio = 1
	longest := resizeW
	if resizeH > resizeW {
		longest = resizeH
	}
	if longest > maxSideLength {
		ratio = float64(maxSideLength) / float64(longest)
		resizeW = int(math.Round(float64(resizeW) * ratio))
		resizeH = int(math.Round(float64(resizeH) * ratio))
	}
	return resizeW, resizeH, ratio
}

// detect runs the DBNet detector and returns padded boxes in source pixels.
func (e *Engine) detect(im *Image) ([]box, error) {
	prob, width, height, ratio, err := e.detectionMap(im)
	if err != nil {
		return nil, err
	}
	return postprocessDetection(prob, width, height, ratio, im.W, im.H), nil
}

func (e *Engine) detectionMap(im *Image) ([]float32, int, int, float64, error) {
	if im.W <= 0 || im.H <= 0 {
		return nil, 0, 0, 0, errors.New("图片尺寸无效")
	}
	longest := im.W
	if im.H > longest {
		longest = im.H
	}
	maxSide := resolveMaxSideLength(longest)
	resizeW, resizeH, ratio := calculateResizeDimensions(im.W, im.H, maxSide)
	paddedW := int(math.Ceil(float64(resizeW)/32.0)) * 32
	paddedH := int(math.Ceil(float64(resizeH)/32.0)) * 32
	if paddedW <= 0 || paddedH <= 0 {
		return nil, 0, 0, 0, errors.New("图片尺寸无效")
	}

	resized := im.scaleBilinear(resizeW, resizeH)
	channelSize := paddedW * paddedH
	tensor := make([]float32, 3*channelSize)
	scaleR := 1.0 / (255.0 * detectionStdR)
	scaleG := 1.0 / (255.0 * detectionStdG)
	scaleB := 1.0 / (255.0 * detectionStdB)
	shiftR := detectionMeanR / detectionStdR
	shiftG := detectionMeanG / detectionStdG
	shiftB := detectionMeanB / detectionStdB
	for y := 0; y < resizeH && y < paddedH; y++ {
		srcRow := resized.Pix[y*resizeW*4:]
		rowOff := y * paddedW
		for x := 0; x < resizeW && x < paddedW; x++ {
			p := srcRow[x*4:]
			i := rowOff + x
			tensor[i] = float32(float64(p[0])*scaleR - shiftR)
			tensor[channelSize+i] = float32(float64(p[1])*scaleG - shiftG)
			tensor[2*channelSize+i] = float32(float64(p[2])*scaleB - shiftB)
		}
	}

	out, dims, err := e.det.Run(tensor, []int64{1, 3, int64(paddedH), int64(paddedW)})
	if err != nil {
		return nil, 0, 0, 0, fmt.Errorf("文字检测失败：%v", err)
	}
	if len(dims) != 4 || dims[1] != 1 {
		return nil, 0, 0, 0, fmt.Errorf("检测模型输出形状异常：%v", dims)
	}
	outH, outW := int(dims[2]), int(dims[3])
	if outW <= 0 || outH <= 0 || outW*outH > len(out) {
		return nil, 0, 0, 0, fmt.Errorf("检测模型输出形状异常：%v", dims)
	}
	// The reference implementation indexes the probability map with the
	// padded input dimensions; both agree in practice.
	gridW, gridH := paddedW, paddedH
	if outW != paddedW || outH != paddedH {
		gridW, gridH = outW, outH
	}
	if gridW*gridH > len(out) {
		return nil, 0, 0, 0, fmt.Errorf("检测模型输出形状异常：%v", dims)
	}
	return out[:gridW*gridH], gridW, gridH, ratio, nil
}

func postprocessDetection(prob []float32, width, height int, ratio float64, originalWidth, originalHeight int) []box {
	fg := make([]bool, width*height)
	for i := 0; i < width*height; i++ {
		p := float64(prob[i])
		if p < 0 {
			p = 0
		} else if p > 1 {
			p = 1
		}
		if math.Round(p*255) != 0 {
			fg[i] = true
		}
	}
	visited := make([]bool, width*height)
	stack := make([]int, 0, 1024)
	boxes := make([]box, 0, 32)
	for start := 0; start < len(fg); start++ {
		if !fg[start] || visited[start] {
			continue
		}
		visited[start] = true
		stack = append(stack[:0], start)
		minX, minY := width, height
		maxX, maxY := -1, -1
		for len(stack) > 0 {
			idx := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x := idx % width
			y := idx / width
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
			for dy := -1; dy <= 1; dy++ {
				ny := y + dy
				if ny < 0 || ny >= height {
					continue
				}
				for dx := -1; dx <= 1; dx++ {
					if dx == 0 && dy == 0 {
						continue
					}
					nx := x + dx
					if nx < 0 || nx >= width {
						continue
					}
					ni := ny*width + nx
					if fg[ni] && !visited[ni] {
						visited[ni] = true
						stack = append(stack, ni)
					}
				}
			}
		}
		rectX, rectY := minX, minY
		rectW, rectH := maxX-minX+1, maxY-minY+1
		if rectW*rectH <= minimumAreaThreshold {
			continue
		}
		verticalPadding := int(math.Round(float64(rectH) * paddingVertical))
		horizontalPadding := int(math.Round(float64(rectH) * paddingHorizontal))
		x := rectX - horizontalPadding
		y := rectY - verticalPadding
		if x < 0 {
			x = 0
		}
		if y < 0 {
			y = 0
		}
		rightEdge := rectX + rectW + horizontalPadding
		if rightEdge > width {
			rightEdge = width
		}
		bottomEdge := rectY + rectH + verticalPadding
		if bottomEdge > height {
			bottomEdge = height
		}
		w := rightEdge - x
		h := bottomEdge - y
		fx := int(math.Round(float64(x) / ratio))
		fy := int(math.Round(float64(y) / ratio))
		if fx < 0 {
			fx = 0
		}
		if fy < 0 {
			fy = 0
		}
		fw := int(math.Round(float64(w) / ratio))
		if fw > originalWidth-fx {
			fw = originalWidth - fx
		}
		fh := int(math.Round(float64(h) / ratio))
		if fh > originalHeight-fy {
			fh = originalHeight - fy
		}
		if fw > 5 && fh > 5 {
			boxes = append(boxes, box{X: fx, Y: fy, W: fw, H: fh})
		}
	}
	return boxes
}

type recResult struct {
	text       string
	confidence float64
	box        box
	positions  []float64
}

func scaleBoxInt(b box, ratio float64) box {
	return box{
		X: int(math.Round(float64(b.X) * ratio)),
		Y: int(math.Round(float64(b.Y) * ratio)),
		W: maxInt(1, int(math.Round(float64(b.W)*ratio))),
		H: maxInt(1, int(math.Round(float64(b.H)*ratio))),
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func groupBoxesIntoLines(boxes []box) [][]box {
	if len(boxes) == 0 {
		return nil
	}
	sorted := append([]box(nil), boxes...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Y != sorted[j].Y {
			return sorted[i].Y < sorted[j].Y
		}
		return sorted[i].X < sorted[j].X
	})
	var lines [][]box
	current := []box{sorted[0]}
	heightSum := float64(sorted[0].H)
	avgHeight := float64(sorted[0].H)
	for i := 1; i < len(sorted); i++ {
		cur, prev := sorted[i], sorted[i-1]
		verticalGap := math.Abs(float64(cur.Y - prev.Y))
		if verticalGap <= avgHeight*0.5 {
			current = append(current, cur)
			heightSum += float64(cur.H)
			avgHeight = heightSum / float64(len(current))
		} else {
			sort.SliceStable(current, func(a, b int) bool { return current[a].X < current[b].X })
			lines = append(lines, current)
			current = []box{cur}
			heightSum = float64(cur.H)
			avgHeight = float64(cur.H)
		}
	}
	if len(current) > 0 {
		sort.SliceStable(current, func(a, b int) bool { return current[a].X < current[b].X })
		lines = append(lines, current)
	}
	return lines
}

type lineJob struct {
	lineBoxes  []box
	crop       *Image
	cropWidths []int // nil for a single box
}

func rotateTallCropIfNeeded(crop *Image) *Image {
	if crop.W <= 0 || crop.H <= 0 {
		return crop
	}
	if float64(crop.H)/float64(crop.W) < 1.5 {
		return crop
	}
	return crop.rotateCCW90()
}

func mergeLineCrop(source *Image, lineBoxes []box) (*Image, []int) {
	minX, minY := lineBoxes[0].X, lineBoxes[0].Y
	maxRight, maxBottom := lineBoxes[0].X+lineBoxes[0].W, lineBoxes[0].Y+lineBoxes[0].H
	for _, b := range lineBoxes[1:] {
		if b.X < minX {
			minX = b.X
		}
		if b.Y < minY {
			minY = b.Y
		}
		if b.X+b.W > maxRight {
			maxRight = b.X + b.W
		}
		if b.Y+b.H > maxBottom {
			maxBottom = b.Y + b.H
		}
	}
	commonHeight := maxBottom - minY
	gap := maxInt(1, int(math.Round(float64(commonHeight)*0.4)))
	widths := make([]int, len(lineBoxes))
	totalWidth := gap * (len(lineBoxes) - 1)
	for i, lb := range lineBoxes {
		stretch := math.Min(float64(commonHeight)/float64(lb.H), maxBoxStretch)
		w := maxInt(1, int(math.Round(float64(lb.W)*stretch)))
		widths[i] = w
		totalWidth += w
	}
	if totalWidth > maxMergedWidth {
		shrink := float64(maxMergedWidth) / float64(totalWidth)
		for i, w := range widths {
			widths[i] = maxInt(1, int(math.Round(float64(w)*shrink)))
		}
		gap = maxInt(1, int(math.Floor(float64(gap)*shrink)))
	}
	commonWidth := gap * (len(lineBoxes) - 1)
	for _, w := range widths {
		commonWidth += w
	}
	merged := newImage(commonWidth, commonHeight)
	merged.fillWhite()
	offsetX := 0
	cropWidths := make([]int, 0, len(lineBoxes))
	for i, lb := range lineBoxes {
		cropped := source.crop(lb.X, lb.Y, lb.W, lb.H)
		if cropped.W > 0 && cropped.H > 0 && widths[i] > 0 && commonHeight > 0 {
			scaled := cropped.scaleBilinear(widths[i], commonHeight)
			for y := 0; y < commonHeight; y++ {
				for x := 0; x < widths[i]; x++ {
					dx := offsetX + x
					if dx < 0 || dx >= merged.W {
						continue
					}
					srcOff := (y*scaled.W + x) * 4
					dstOff := (y*merged.W + dx) * 4
					copy(merged.Pix[dstOff:dstOff+4], scaled.Pix[srcOff:srcOff+4])
				}
			}
		}
		trailingGap := 0
		if i < len(lineBoxes)-1 {
			trailingGap = gap
		}
		cropWidths = append(cropWidths, widths[i]+trailingGap)
		offsetX += widths[i] + trailingGap
	}
	return merged, cropWidths
}

type preppedCrop struct {
	width int
	plane []float32 // 48 x width normalized red channel
}

func preprocessCrop(crop *Image) preppedCrop {
	if crop.W <= 0 || crop.H <= 0 {
		return preppedCrop{}
	}
	aspect := float64(crop.W) / float64(crop.H)
	resizedWidth := maxInt(minCropWidth, int(math.Round(float64(recognitionImageHeight)*aspect)))
	srcR := make([]byte, crop.W*crop.H)
	for i := 0; i < crop.W*crop.H; i++ {
		srcR[i] = crop.Pix[i*4]
	}
	resized := scaleChannelBilinear(srcR, crop.W, crop.H, resizedWidth, recognitionImageHeight)
	plane := make([]float32, recognitionImageHeight*resizedWidth)
	const inv1275 = 1.0 / 127.5
	for i, v := range resized {
		plane[i] = float32(float64(v)*inv1275 - 1)
	}
	return preppedCrop{width: resizedWidth, plane: plane}
}

func (e *Engine) recognizeCrops(crops []*Image) ([]decodedText, error) {
	out := make([]decodedText, len(crops))
	if len(crops) == 0 {
		return out, nil
	}
	prepped := make([]preppedCrop, len(crops))
	order := make([]int, len(crops))
	for i, crop := range crops {
		prepped[i] = preprocessCrop(crop)
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		return prepped[order[a]].width < prepped[order[b]].width
	})
	batchSize := 1
	if e.recDynamicBatch {
		batchSize = recognitionBatchSize
	}
	for start := 0; start < len(order); start += batchSize {
		end := start + batchSize
		if end > len(order) {
			end = len(order)
		}
		chunk := order[start:end]
		maxWidth := 1
		for _, idx := range chunk {
			if prepped[idx].width > maxWidth {
				maxWidth = prepped[idx].width
			}
		}
		channelSize := recognitionImageHeight * maxWidth
		stacked := make([]float32, len(chunk)*3*channelSize)
		for row, idx := range chunk {
			p := prepped[idx]
			if p.width <= 0 {
				continue
			}
			rowBase := row * 3 * channelSize
			for c := 0; c < 3; c++ {
				for y := 0; y < recognitionImageHeight; y++ {
					srcOff := y * p.width
					dstOff := rowBase + (c*recognitionImageHeight+y)*maxWidth
					copy(stacked[dstOff:dstOff+p.width], p.plane[srcOff:srcOff+p.width])
					edge := p.plane[srcOff+p.width-1]
					for x := p.width; x < maxWidth; x++ {
						stacked[dstOff+x] = edge
					}
				}
			}
		}
		output, dims, err := e.rec.Run(stacked, []int64{int64(len(chunk)), 3, recognitionImageHeight, int64(maxWidth)})
		if err != nil {
			return nil, fmt.Errorf("文字识别失败：%v", err)
		}
		if len(dims) != 3 {
			return nil, fmt.Errorf("识别模型输出形状异常：%v", dims)
		}
		seqLen := int(dims[1])
		numClasses := int(dims[2])
		if seqLen <= 0 || numClasses <= 0 {
			return nil, fmt.Errorf("识别模型输出形状异常：%v", dims)
		}
		rowSize := seqLen * numClasses
		for row, idx := range chunk {
			if rowSize <= 0 || (row+1)*rowSize > len(output) {
				return nil, errors.New("识别模型输出数据不完整")
			}
			tensorWidth := prepped[idx].width
			if tensorWidth <= 0 {
				out[idx] = decodedText{}
				continue
			}
			widthShare := float64(tensorWidth) / float64(maxWidth)
			validSeq := int(math.Ceil(float64(seqLen) * widthShare))
			if validSeq < 1 {
				validSeq = 1
			}
			if validSeq > seqLen {
				validSeq = seqLen
			}
			rowData := output[row*rowSize : row*rowSize+validSeq*numClasses]
			out[idx] = decodeLogitsRow(rowData, validSeq, numClasses, e.dict, false)
		}
	}
	return out, nil
}

func sortByReadingOrder(results []recResult) []recResult {
	sorted := append([]recResult(nil), results...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i].box, sorted[j].box
		if math.Abs(float64(a.Y-b.Y)) < float64(a.H+b.H)/4.0 {
			return a.X < b.X
		}
		return a.Y < b.Y
	})
	return sorted
}

func (e *Engine) recognizeBoxes(im *Image, boxes []box) ([]recResult, error) {
	valid := make([]box, 0, len(boxes))
	for _, b := range boxes {
		if b.W > 0 && b.H > 0 {
			valid = append(valid, b)
		}
	}
	if len(valid) == 0 {
		return nil, nil
	}
	// buildCropCanvas: very large sources are scaled down before cropping.
	source := im
	cropRatio := 1.0
	longest := im.W
	if im.H > longest {
		longest = im.H
	}
	if longest > maxCropSourceSide {
		resizeW, resizeH, ratio := calculateResizeDimensions(im.W, im.H, maxCropSourceSide)
		source = im.scaleBilinear(resizeW, resizeH)
		cropRatio = ratio
	}
	cropBoxes := valid
	if cropRatio != 1 {
		cropBoxes = make([]box, len(valid))
		for i, b := range valid {
			cropBoxes[i] = scaleBoxInt(b, cropRatio)
		}
	}
	lines := groupBoxesIntoLines(cropBoxes)
	jobs := make([]lineJob, 0, len(lines))
	crops := make([]*Image, 0, len(lines))
	for _, lineBoxes := range lines {
		if len(lineBoxes) == 0 {
			continue
		}
		if len(lineBoxes) == 1 {
			lb := lineBoxes[0]
			crop := rotateTallCropIfNeeded(source.crop(lb.X, lb.Y, lb.W, lb.H))
			crops = append(crops, crop)
			jobs = append(jobs, lineJob{lineBoxes: lineBoxes, crop: crop, cropWidths: nil})
		} else {
			merged, cropWidths := mergeLineCrop(source, lineBoxes)
			crops = append(crops, merged)
			jobs = append(jobs, lineJob{lineBoxes: lineBoxes, crop: merged, cropWidths: cropWidths})
		}
	}
	recognized, err := e.recognizeCrops(crops)
	if err != nil {
		return nil, err
	}
	results := make([]recResult, 0, len(cropBoxes))
	for i, job := range jobs {
		rec := recognized[i]
		if job.cropWidths == nil {
			if len(job.lineBoxes) == 0 {
				continue
			}
			results = append(results, recResult{text: rec.text, confidence: rec.confidence, box: job.lineBoxes[0]})
		} else {
			pieces := splitTextByPositions(rec.text, rec.positions, job.cropWidths)
			for j, lb := range job.lineBoxes {
				piece := ""
				if j < len(pieces) {
					piece = strings.TrimSpace(pieces[j])
				}
				results = append(results, recResult{text: piece, confidence: rec.confidence, box: lb})
			}
		}
	}
	if cropRatio != 1 {
		for i := range results {
			results[i].box = scaleBoxInt(results[i].box, 1/cropRatio)
		}
	}
	return sortByReadingOrder(results), nil
}

type groupedLine struct {
	items []recResult
}

func groupResultsByLine(results []recResult) ([]groupedLine, string, float64) {
	if len(results) == 0 {
		return nil, "", 0
	}
	var lines [][]recResult
	var current []recResult
	first := results[0]
	currentY := float64(first.box.Y)
	avgHeight := float64(first.box.H)
	for _, result := range results {
		b := result.box
		if math.Abs(float64(b.Y)-currentY) < avgHeight/2.0 {
			current = append(current, result)
			avgHeight = (avgHeight*float64(len(current)-1) + float64(b.H)) / float64(len(current))
		} else {
			sort.SliceStable(current, func(a, b int) bool { return current[a].box.X < current[b].box.X })
			lines = append(lines, current)
			current = []recResult{result}
			currentY = float64(b.Y)
			avgHeight = float64(b.H)
		}
	}
	if len(current) > 0 {
		sort.SliceStable(current, func(a, b int) bool { return current[a].box.X < current[b].box.X })
		lines = append(lines, current)
	}
	textLines := make([]string, len(lines))
	totalConfidence := 0.0
	totalItems := 0
	out := make([]groupedLine, 0, len(lines))
	for i, line := range lines {
		parts := make([]string, len(line))
		for j, item := range line {
			parts[j] = item.text
			totalConfidence += item.confidence
			totalItems++
		}
		textLines[i] = strings.Join(parts, " ")
		out = append(out, groupedLine{items: line})
	}
	conf := 0.0
	if totalItems > 0 {
		conf = totalConfidence / float64(totalItems)
	}
	return out, strings.Join(textLines, "\n"), conf
}

func cleanText(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		if r == '\uFFFD' {
			continue
		}
		if (r <= 0x08) || r == 0x0B || r == 0x0C || (r >= 0x0E && r <= 0x1F) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func truncateUTF16(s string, maxUnits int) string {
	if maxUnits <= 0 || len(s) == 0 {
		return ""
	}
	units := 0
	for i, r := range s {
		n := utf16.RuneLen(r)
		if n < 0 {
			n = 1
		}
		if units+n > maxUnits {
			return s[:i]
		}
		units += n
	}
	return s
}

// Recognize decodes image bytes and runs the full detection/recognition
// pipeline. msStart lets the caller include engine initialization in ms.
func (e *Engine) Recognize(imageBytes []byte, started time.Time) (Result, error) {
	im, err := decodeImage(imageBytes)
	if err != nil {
		return Result{}, err
	}
	boxes, err := e.detect(im)
	if err != nil {
		return Result{}, err
	}
	result := Result{}
	if len(boxes) > 0 {
		recResults, err := e.recognizeBoxes(im, boxes)
		if err != nil {
			return Result{}, err
		}
		grouped, _, _ := groupResultsByLine(recResults)
		lines := make([]Line, 0, len(recResults))
		for _, group := range grouped {
			for _, item := range group.items {
				text := cleanText(item.text)
				if text == "" {
					continue
				}
				lines = append(lines, Line{
					Text:       text,
					Confidence: item.confidence,
					Box: LineBox{
						X:      float64(item.box.X),
						Y:      float64(item.box.Y),
						Width:  float64(item.box.W),
						Height: float64(item.box.H),
					},
				})
				if len(lines) >= 400 {
					break
				}
			}
			if len(lines) >= 400 {
				break
			}
		}
		texts := make([]string, len(lines))
		for i, line := range lines {
			texts[i] = line.Text
		}
		result.Lines = lines
		result.Text = truncateUTF16(strings.Join(texts, "\n"), 20000)
	}
	if !started.IsZero() {
		result.Ms = time.Since(started).Milliseconds()
	}
	return result, nil
}
