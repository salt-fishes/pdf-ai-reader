package main

import (
	"context"
	"errors"
	"sync"
)

// OcrModelId selects one of the PP-OCRv6 model triplets.
type OcrModelId string

const (
	OcrModelTiny   OcrModelId = "v6-tiny"
	OcrModelSmall  OcrModelId = "v6-small"
	OcrModelMedium OcrModelId = "v6-medium"
)

// OcrModelSpeed describes a model's speed/accuracy trade-off.
type OcrModelSpeed string

const (
	OcrSpeedFast     OcrModelSpeed = "fast"
	OcrSpeedBalanced OcrModelSpeed = "balanced"
	OcrSpeedAccurate OcrModelSpeed = "accurate"
)

// OcrPhase tells which download phase is active.
type OcrPhase string

const (
	OcrPhaseRuntime OcrPhase = "runtime"
	OcrPhaseModel   OcrPhase = "model"
)

// OcrPriority orders recognition jobs.
type OcrPriority string

const (
	OcrPriorityHigh   OcrPriority = "high"
	OcrPriorityNormal OcrPriority = "normal"
	OcrPriorityLow    OcrPriority = "low"
)

// OcrModelInfo describes one downloadable OCR model.
type OcrModelInfo struct {
	ID          OcrModelId    `json:"id"`
	Label       string        `json:"label"`
	Speed       OcrModelSpeed `json:"speed"`
	Note        string        `json:"note"`
	ApproxBytes int64         `json:"approxBytes"`
	Installed   bool          `json:"installed"`
	Downloading bool          `json:"downloading"`
	Progress    float64       `json:"progress"`
}

// OcrRuntimeStatus describes the optional ONNX Runtime pack.
type OcrRuntimeStatus struct {
	Installed    bool    `json:"installed"`
	Downloading  bool    `json:"downloading"`
	Downloaded   int64   `json:"downloaded"`
	Total        int64   `json:"total"`
	Progress     float64 `json:"progress"`
	ApproxBytes  int64   `json:"approxBytes"`
	Downloadable bool    `json:"downloadable"`
	Error        *string `json:"error"`
}

// OcrStatus is the combined OCR state polled by the settings page.
type OcrStatus struct {
	Installed       bool             `json:"installed"`
	Ready           bool             `json:"ready"`
	Downloading     bool             `json:"downloading"`
	Downloaded      int64            `json:"downloaded"`
	Total           int64            `json:"total"`
	Progress        float64          `json:"progress"`
	Model           string           `json:"model"`
	ActiveModel     OcrModelId       `json:"activeModel"`
	AvailableModels []OcrModelInfo   `json:"availableModels"`
	InstalledModels []OcrModelId     `json:"installedModels"`
	Error           *string          `json:"error"`
	Dir             string           `json:"dir"`
	Busy            bool             `json:"busy"`
	Queued          int              `json:"queued"`
	Runtime         OcrRuntimeStatus `json:"runtime"`
	Phase           *OcrPhase        `json:"phase"`
}

// OcrLineBox is a detected text box in the source image's pixels.
type OcrLineBox struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// OcrLine is one recognized text line.
type OcrLine struct {
	Text       string     `json:"text"`
	Confidence float64    `json:"confidence"`
	Box        OcrLineBox `json:"box"`
}

// OcrResult is the output of one page recognition.
type OcrResult struct {
	Text  string    `json:"text"`
	Lines []OcrLine `json:"lines"`
	Ms    int64     `json:"ms"`
}

// OcrSourceFile is one file of a model triplet.
type OcrSourceFile struct {
	Name  string `json:"name"`
	URL   string `json:"url"`
	Bytes int64  `json:"bytes"`
}

// OcrSourceModel lists the files of one model.
type OcrSourceModel struct {
	ID    OcrModelId      `json:"id"`
	Label string          `json:"label"`
	Files []OcrSourceFile `json:"files"`
}

// OcrOfficialBaseURLs are the built-in mirror roots per model size.
type OcrOfficialBaseURLs struct {
	Tiny   string `json:"tiny"`
	Small  string `json:"small"`
	Medium string `json:"medium"`
}

// OcrSourceInfo describes the model download source settings.
type OcrSourceInfo struct {
	CustomBaseURL    *string             `json:"customBaseUrl"`
	DefaultBaseURL   string              `json:"defaultBaseUrl"`
	OfficialBaseURLs OcrOfficialBaseURLs `json:"officialBaseUrls"`
	Models           []OcrSourceModel    `json:"models"`
}

// OcrSourceProbe is one probe result of a custom source test.
type OcrSourceProbe struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	OK     bool   `json:"ok"`
	Status int    `json:"status"`
	Bytes  int64  `json:"bytes"`
	Error  string `json:"error,omitempty"`
}

// OcrSourceTest is the result of testing a model download source.
type OcrSourceTest struct {
	BaseURL string           `json:"baseUrl"`
	Files   []OcrSourceProbe `json:"files"`
	OK      bool             `json:"ok"`
}

// Ocr exposes OCR status and recognition to the page. Phase 1 keeps the
// interface in place; Phase 2 fills in the pure-Go ONNX Runtime pipeline.
type Ocr struct {
	mu  sync.Mutex
	dir string
}

func (o *Ocr) setDir(dir string) {
	o.mu.Lock()
	o.dir = dir
	o.mu.Unlock()
}

func (o *Ocr) modelsDir() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.dir == "" {
		return ""
	}
	return o.dir + `\ocr-models`
}

func ocrStubModels() []OcrModelInfo {
	return []OcrModelInfo{
		{ID: OcrModelTiny, Label: "PP-OCRv6 tiny", Speed: OcrSpeedFast, Note: "随桌面版分发，速度最快、内存最低，适合日常阅读。", ApproxBytes: 6_270_385},
		{ID: OcrModelSmall, Label: "PP-OCRv6 small", Speed: OcrSpeedBalanced, Note: "按需下载，精度和速度平衡，适合表格、脚注较多的文档。", ApproxBytes: 12_000_000},
		{ID: OcrModelMedium, Label: "PP-OCRv6 medium", Speed: OcrSpeedAccurate, Note: "按需下载，精度最高但更慢、更占内存，适合低质量扫描件。", ApproxBytes: 27_000_000},
	}
}

// Status returns the current OCR installation state.
func (o *Ocr) Status() (OcrStatus, error) {
	return OcrStatus{
		Installed:       false,
		Ready:           false,
		Downloading:     false,
		Model:           "PP-OCRv6 tiny",
		ActiveModel:     OcrModelTiny,
		AvailableModels: ocrStubModels(),
		InstalledModels: []OcrModelId{},
		Error:           nil,
		Dir:             o.modelsDir(),
		Runtime: OcrRuntimeStatus{
			Installed:    false,
			Downloadable: true,
			ApproxBytes:  31_000_000,
		},
	}, nil
}

const ocrDefaultBase = "https://github.com/GreatV/oar-ocr/releases/download/v0.7.0"

// Source returns the model download source configuration.
func (o *Ocr) Source() (OcrSourceInfo, error) {
	return OcrSourceInfo{
		DefaultBaseURL: ocrDefaultBase,
		OfficialBaseURLs: OcrOfficialBaseURLs{
			Tiny:   ocrDefaultBase,
			Small:  "https://huggingface.co/snowfluke/ppu-paddle-ocr-models/resolve/main",
			Medium: "https://huggingface.co/snowfluke/ppu-paddle-ocr-models/resolve/main",
		},
		Models: []OcrSourceModel{
			{ID: OcrModelTiny, Label: "PP-OCRv6 tiny", Files: []OcrSourceFile{
				{Name: "det.onnx", URL: ocrDefaultBase + "/pp-ocrv6_tiny_det.onnx", Bytes: 1_780_590},
				{Name: "rec.onnx", URL: ocrDefaultBase + "/pp-ocrv6_tiny_rec.onnx", Bytes: 4_462_639},
				{Name: "dict.txt", URL: ocrDefaultBase + "/pp-ocrv6_tiny_dict.txt", Bytes: 27_156},
			}},
			{ID: OcrModelSmall, Label: "PP-OCRv6 small", Files: []OcrSourceFile{
				{Name: "det.ort", URL: "https://huggingface.co/snowfluke/ppu-paddle-ocr-models/resolve/main/detection/ort/PP-OCRv6_small_det.ort", Bytes: 2_200_000},
				{Name: "rec.ort", URL: "https://huggingface.co/snowfluke/ppu-paddle-ocr-models/resolve/main/recognition/ort/PP-OCRv6_small_rec.ort", Bytes: 9_800_000},
				{Name: "dict.txt", URL: "https://huggingface.co/snowfluke/ppu-paddle-ocr-models/resolve/main/recognition/ppocrv6_dict.txt", Bytes: 30_000},
			}},
			{ID: OcrModelMedium, Label: "PP-OCRv6 medium", Files: []OcrSourceFile{
				{Name: "det.ort", URL: "https://huggingface.co/snowfluke/ppu-paddle-ocr-models/resolve/main/detection/ort/PP-OCRv6_medium_det.ort", Bytes: 4_600_000},
				{Name: "rec.ort", URL: "https://huggingface.co/snowfluke/ppu-paddle-ocr-models/resolve/main/recognition/ort/PP-OCRv6_medium_rec.ort", Bytes: 22_000_000},
				{Name: "dict.txt", URL: "https://huggingface.co/snowfluke/ppu-paddle-ocr-models/resolve/main/recognition/ppocrv6_dict.txt", Bytes: 30_000},
			}},
		},
	}, nil
}

// SaveSource is completed in Phase 2 together with the download pipeline.
func (o *Ocr) SaveSource(baseURL string) (OcrSourceInfo, error) {
	return OcrSourceInfo{}, errors.New("OCR 组件将在下一阶段接入")
}

// ResetSource restores the default model download source.
func (o *Ocr) ResetSource() (OcrSourceInfo, error) {
	return o.Source()
}

// TestSource probes a model download source.
func (o *Ocr) TestSource(baseURL string, model OcrModelId) (OcrSourceTest, error) {
	return OcrSourceTest{}, errors.New("OCR 组件将在下一阶段接入")
}

// Install starts downloading the runtime pack and model.
func (o *Ocr) Install(model OcrModelId) error {
	return errors.New("OCR 组件将在下一阶段接入")
}

// Repair re-downloads the OCR runtime pack.
func (o *Ocr) Repair() error {
	return errors.New("OCR 组件将在下一阶段接入")
}

// SetModel switches the active OCR model.
func (o *Ocr) SetModel(model OcrModelId) (OcrStatus, error) {
	return o.Status()
}

// Recognize runs OCR on raw image bytes.
func (o *Ocr) Recognize(ctx context.Context, image []byte, mime string, priority OcrPriority) (OcrResult, error) {
	return OcrResult{}, errors.New("OCR 组件将在下一阶段接入")
}

// RecognizeDataURL runs OCR on a data:image/... URL.
func (o *Ocr) RecognizeDataURL(ctx context.Context, image string) (OcrResult, error) {
	return OcrResult{}, errors.New("OCR 组件将在下一阶段接入")
}
