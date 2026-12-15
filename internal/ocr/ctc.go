package ocr

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	blankIndex   = 0
	unkToken     = "<unk>"
	minCropWidth = 8

	gapQuantaCrossClass = 1.5
	gapQuantaSameClass  = 2.5
)

var (
	dictSplitRe  = regexp.MustCompile(`\r?\n`)
	fullwidthOff = 65248
)

// parseDictionary mirrors parseDictionary() in ppu-paddle-ocr.
func parseDictionary(content string) []string {
	return dictSplitRe.Split(content, -1)
}

func alignDictionaryToClasses(dict []string, numClasses int) []string {
	if len(dict) == numClasses {
		return dict
	}
	entries := dropTrailingBlanks(dict)
	if len(entries) == numClasses {
		return entries
	}
	aligned := make([]string, 0, len(entries)+2)
	aligned = append(aligned, "")
	if len(entries) > 0 && entries[0] == "" {
		aligned = append(aligned, entries[1:]...)
	} else {
		aligned = append(aligned, entries...)
	}
	if len(aligned) == numClasses-1 {
		aligned = append(aligned, "")
	}
	return aligned
}

func dropTrailingBlanks(entries []string) []string {
	end := len(entries)
	for end > 0 && entries[end-1] == "" {
		end--
	}
	return entries[:end]
}

func charClass(ch string) int {
	for _, r := range ch {
		if unicode.IsLetter(r) {
			return 0
		}
		if unicode.IsNumber(r) {
			return 1
		}
		break
	}
	return 2
}

func injectGapSpaces(chars []string, positions []float64) ([]string, []float64) {
	if len(chars) < 4 {
		return chars, positions
	}
	deltas := make([]float64, 0, len(positions)-1)
	for i := 1; i < len(positions); i++ {
		deltas = append(deltas, positions[i]-positions[i-1])
	}
	sorted := append([]float64(nil), deltas...)
	slices.Sort(sorted)
	median := 0.0
	if len(sorted) > 0 {
		median = sorted[len(sorted)/2]
	}
	if median <= 0 {
		return chars, positions
	}
	quantum := 0.0
	for _, d := range sorted {
		if d > 0 {
			quantum = d
			break
		}
	}
	if quantum <= 0 {
		return chars, positions
	}
	for i := len(chars) - 1; i >= 1; i-- {
		prev := positions[i-1]
		curr := positions[i]
		k := gapQuantaCrossClass
		if charClass(chars[i]) == charClass(chars[i-1]) {
			k = gapQuantaSameClass
		}
		if curr-prev > median+k*quantum && chars[i] != " " && chars[i-1] != " " && chars[i] != chars[i-1] {
			chars = slices.Insert(chars, i, " ")
			positions = slices.Insert(positions, i, (prev+curr)/2)
		}
	}
	return chars, positions
}

func refineDecodedChars(chars []string) []string {
	for i := len(chars) - 1; i >= 1; i-- {
		if chars[i] == " " && chars[i-1] == " " {
			chars = slices.Delete(chars, i, i+1)
		}
	}
	if isCJKJoined(chars) {
		return chars
	}
	for i, ch := range chars {
		if ch == "" {
			continue
		}
		r := []rune(ch)[0]
		if r >= 65281 && r <= 65374 {
			chars[i] = string(rune(int(r) - fullwidthOff))
		} else if r == 12288 {
			chars[i] = " "
		}
	}
	return chars
}

func isCJKJoined(chars []string) bool {
	for _, ch := range chars {
		for _, r := range ch {
			if (r >= 0x2E80 && r <= 0x9FFF) || (r >= 0xAC00 && r <= 0xD7AF) || (r >= 0xF900 && r <= 0xFAFF) {
				return true
			}
		}
	}
	return false
}

type decodedText struct {
	text       string
	confidence float64
	positions  []float64
}

func ctcGreedyDecode(logits []float32, sequenceLength, numClasses int, charDict []string, spaceRecovery bool) decodedText {
	dictLen := len(charDict)
	lastDictIndex := dictLen - 1
	emitted := make([]string, 0, sequenceLength)
	positions := make([]float64, 0, sequenceLength)
	lastCharIndex := -1
	confidenceSum := 0.0
	confidenceCount := 0
	for t := 0; t < sequenceLength; t++ {
		base := t * numClasses
		if base+numClasses > len(logits) {
			break
		}
		maxProb := logits[base]
		maxIndex := 0
		for c := 1; c < numClasses; c++ {
			prob := logits[base+c]
			if prob > maxProb {
				maxProb = prob
				maxIndex = c
			}
		}
		if maxIndex == blankIndex || maxIndex == lastCharIndex {
			lastCharIndex = maxIndex
			continue
		}
		if maxIndex >= 0 && maxIndex < dictLen {
			if spaceRecovery && maxIndex != lastDictIndex && logits[base+lastDictIndex] > 0.001 && (len(emitted) == 0 || emitted[len(emitted)-1] != " ") {
				emitted = append(emitted, " ")
				positions = append(positions, (float64(t)+0.5)/float64(sequenceLength))
			}
			ch := charDict[maxIndex]
			if maxIndex == lastDictIndex {
				if ch != unkToken {
					emitted = append(emitted, " ")
					confidenceSum += float64(maxProb)
					confidenceCount++
					positions = append(positions, (float64(t)+0.5)/float64(sequenceLength))
				}
			} else {
				emitted = append(emitted, ch)
				confidenceSum += float64(maxProb)
				confidenceCount++
				positions = append(positions, (float64(t)+0.5)/float64(sequenceLength))
			}
		}
		lastCharIndex = maxIndex
	}
	emitted, positions = injectGapSpaces(emitted, positions)
	emitted = refineDecodedChars(emitted)
	confidence := 0.0
	if confidenceCount > 0 {
		confidence = confidenceSum / float64(confidenceCount)
	}
	return decodedText{
		text:       strings.Join(emitted, ""),
		confidence: confidence,
		positions:  positions,
	}
}

func decodeResults(output []float32, dims []int64, dict []string, numClassesFromShape int, spaceRecovery bool) decodedText {
	if len(dict) == 0 || len(dims) < 2 {
		return decodedText{}
	}
	sequenceLength := int(dims[1])
	numClasses := numClassesFromShape
	if len(dims) >= 3 {
		numClasses = int(dims[2])
	}
	if sequenceLength <= 0 || numClasses <= 0 {
		return decodedText{}
	}
	aligned := alignDictionaryToClasses(dict, numClasses)
	return ctcGreedyDecode(output, sequenceLength, numClasses, aligned, spaceRecovery)
}

func decodeLogitsRow(row []float32, sequenceLength, numClasses int, dict []string, spaceRecovery bool) decodedText {
	aligned := alignDictionaryToClasses(dict, numClasses)
	return ctcGreedyDecode(row, sequenceLength, numClasses, aligned, spaceRecovery)
}

func splitTextByPositions(text string, positions []float64, segmentWidths []int) []string {
	chars := []rune(text)
	if len(positions) != len(chars) || len(segmentWidths) == 0 {
		return splitBatchTextByWidths(text, segmentWidths)
	}
	totalWidth := 0
	for _, w := range segmentWidths {
		totalWidth += w
	}
	result := make([]string, len(segmentWidths))
	seg := 0
	segEnd := float64(segmentWidths[0]) / float64(totalWidth)
	for i, ch := range chars {
		pos := positions[i]
		for pos >= segEnd && seg < len(segmentWidths)-1 {
			seg++
			segEnd += float64(segmentWidths[seg]) / float64(totalWidth)
		}
		result[seg] += string(ch)
	}
	return result
}

const cutSnapRange = 4

func splitBatchTextByWidths(text string, cropWidths []int) []string {
	if len(cropWidths) == 1 {
		return []string{text}
	}
	totalWidth := 0
	for _, w := range cropWidths {
		totalWidth += w
	}
	chars := []rune(text)
	charWidth := 0.0
	if len(chars) > 0 {
		charWidth = float64(totalWidth) / float64(len(chars))
	}
	result := make([]string, 0, len(cropWidths))
	charIdx := 0
	for i := 0; i < len(cropWidths); i++ {
		if i == len(cropWidths)-1 {
			result = append(result, string(chars[charIdx:]))
			break
		}
		ideal := charIdx
		if charWidth > 0 {
			ideal = charIdx + int(math.Round(float64(cropWidths[i])/charWidth))
		}
		if ideal > len(chars) {
			ideal = len(chars)
		}
		cut := ideal
		skipSpace := false
		for d := 0; d <= cutSnapRange && !skipSpace; d++ {
			for _, cand := range []int{ideal - d, ideal + d} {
				if cand > charIdx && cand < len(chars) && unicode.IsSpace(chars[cand]) {
					cut = cand
					skipSpace = true
					break
				}
			}
		}
		if cut < charIdx {
			cut = charIdx
		}
		if cut > len(chars) {
			cut = len(chars)
		}
		result = append(result, string(chars[charIdx:cut]))
		if skipSpace {
			charIdx = cut + 1
		} else {
			charIdx = cut
		}
	}
	return result
}
