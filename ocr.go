package main

import (
	"context"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
	"sync"
	"unicode"

	"github.com/egoist/mygo/netproxy"

	"wenshu/internal/ocr"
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

// Ocr exposes OCR status, model management and recognition to the page.
type Ocr struct {
	mu  sync.Mutex
	dir string
	mgr *ocr.Manager
}

func (o *Ocr) setDir(dir string) {
	o.mu.Lock()
	o.dir = dir
	if o.mgr == nil {
		o.mgr = o.newManagerLocked()
	}
	o.mu.Unlock()
}

func (o *Ocr) newManagerLocked() *ocr.Manager {
	return ocr.NewManager(ocr.Config{
		DataDir:    o.dir,
		AppVersion: appVersion,
		Bundled:    bundledOcrModels(),
		Transport:  netproxy.Transport(),
	})
}

func (o *Ocr) manager() *ocr.Manager {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.mgr == nil {
		o.mgr = o.newManagerLocked()
	}
	return o.mgr
}

func copyStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func mapOcrStatus(s ocr.StatusInfo) OcrStatus {
	available := make([]OcrModelInfo, 0, len(s.AvailableModels))
	for _, m := range s.AvailableModels {
		available = append(available, OcrModelInfo{
			ID:          OcrModelId(m.ID),
			Label:       m.Label,
			Speed:       OcrModelSpeed(m.Speed),
			Note:        m.Note,
			ApproxBytes: m.ApproxBytes,
			Installed:   m.Installed,
			Downloading: m.Downloading,
			Progress:    m.Progress,
		})
	}
	installed := make([]OcrModelId, 0, len(s.InstalledModels))
	for _, id := range s.InstalledModels {
		installed = append(installed, OcrModelId(id))
	}
	var phase *OcrPhase
	if s.Phase != nil {
		p := OcrPhase(*s.Phase)
		phase = &p
	}
	return OcrStatus{
		Installed:       s.Installed,
		Ready:           s.Ready,
		Downloading:     s.Downloading,
		Downloaded:      s.Downloaded,
		Total:           s.Total,
		Progress:        s.Progress,
		Model:           s.Model,
		ActiveModel:     OcrModelId(s.ActiveModel),
		AvailableModels: available,
		InstalledModels: installed,
		Error:           copyStringPtr(s.Error),
		Dir:             s.Dir,
		Busy:            s.Busy,
		Queued:          s.Queued,
		Runtime: OcrRuntimeStatus{
			Installed:    s.Runtime.Installed,
			Downloading:  s.Runtime.Downloading,
			Downloaded:   s.Runtime.Downloaded,
			Total:        s.Runtime.Total,
			Progress:     s.Runtime.Progress,
			ApproxBytes:  s.Runtime.ApproxBytes,
			Downloadable: s.Runtime.Downloadable,
			Error:        copyStringPtr(s.Runtime.Error),
		},
		Phase: phase,
	}
}

func mapOcrSource(info ocr.SourceInfo) OcrSourceInfo {
	models := make([]OcrSourceModel, 0, len(info.Models))
	for _, m := range info.Models {
		files := make([]OcrSourceFile, 0, len(m.Files))
		for _, f := range m.Files {
			files = append(files, OcrSourceFile{Name: f.Name, URL: f.URL, Bytes: f.Bytes})
		}
		models = append(models, OcrSourceModel{ID: OcrModelId(m.ID), Label: m.Label, Files: files})
	}
	return OcrSourceInfo{
		CustomBaseURL:  copyStringPtr(info.CustomBaseURL),
		DefaultBaseURL: info.DefaultBaseURL,
		OfficialBaseURLs: OcrOfficialBaseURLs{
			Tiny:   info.OfficialBaseURLs.Tiny,
			Small:  info.OfficialBaseURLs.Small,
			Medium: info.OfficialBaseURLs.Medium,
		},
		Models: models,
	}
}

func mapOcrSourceTest(test ocr.SourceTest) OcrSourceTest {
	files := make([]OcrSourceProbe, 0, len(test.Files))
	for _, f := range test.Files {
		files = append(files, OcrSourceProbe{
			Name:   f.Name,
			URL:    f.URL,
			OK:     f.OK,
			Status: f.Status,
			Bytes:  f.Bytes,
			Error:  f.Error,
		})
	}
	return OcrSourceTest{BaseURL: test.BaseURL, Files: files, OK: test.OK}
}

func mapOcrResult(res ocr.Result) OcrResult {
	lines := make([]OcrLine, 0, len(res.Lines))
	for _, line := range res.Lines {
		lines = append(lines, OcrLine{
			Text:       line.Text,
			Confidence: line.Confidence,
			Box: OcrLineBox{
				X:      line.Box.X,
				Y:      line.Box.Y,
				Width:  line.Box.Width,
				Height: line.Box.Height,
			},
		})
	}
	return OcrResult{Text: res.Text, Lines: lines, Ms: res.Ms}
}

// Status returns the current OCR installation state.
func (o *Ocr) Status() (OcrStatus, error) {
	return mapOcrStatus(o.manager().Status()), nil
}

// Source returns the model download source configuration.
func (o *Ocr) Source() (OcrSourceInfo, error) {
	return mapOcrSource(o.manager().Source()), nil
}

// SaveSource persists a custom model mirror root.
func (o *Ocr) SaveSource(baseURL string) (OcrSourceInfo, error) {
	info, err := o.manager().SaveSource(baseURL)
	if err != nil {
		return OcrSourceInfo{}, err
	}
	return mapOcrSource(info), nil
}

// ResetSource restores the default model download source.
func (o *Ocr) ResetSource() (OcrSourceInfo, error) {
	info, err := o.manager().ResetSource()
	if err != nil {
		return OcrSourceInfo{}, err
	}
	return mapOcrSource(info), nil
}

// TestSource probes a model download source.
func (o *Ocr) TestSource(baseURL string, model OcrModelId) (OcrSourceTest, error) {
	result, err := o.manager().TestSource(baseURL, ocr.ModelID(model))
	if err != nil {
		return OcrSourceTest{}, err
	}
	return mapOcrSourceTest(result), nil
}

// Install starts downloading the runtime pack and model.
func (o *Ocr) Install(model OcrModelId) error {
	return o.manager().Install(ocr.ModelID(model))
}

// Repair re-downloads the OCR runtime pack.
func (o *Ocr) Repair() error {
	return o.manager().Repair()
}

// SetModel switches the active OCR model.
func (o *Ocr) SetModel(model OcrModelId) (OcrStatus, error) {
	status, err := o.manager().SetModel(ocr.ModelID(model))
	if err != nil {
		return OcrStatus{}, err
	}
	return mapOcrStatus(status), nil
}

// Recognize runs OCR on raw image bytes.
func (o *Ocr) Recognize(ctx context.Context, image []byte, mime string, priority OcrPriority) (OcrResult, error) {
	result, err := o.manager().Recognize(ctx, image, mime, ocr.Priority(priority))
	if err != nil {
		return OcrResult{}, err
	}
	return mapOcrResult(result), nil
}

var ocrDataURLRe = regexp.MustCompile(`^data:image/(png|jpeg|webp);base64,([A-Za-z0-9+/=\s]+)$`)

// RecognizeDataURL runs OCR on a data:image/... URL.
func (o *Ocr) RecognizeDataURL(ctx context.Context, image string) (OcrResult, error) {
	match := ocrDataURLRe.FindStringSubmatch(image)
	if match == nil {
		return OcrResult{}, errors.New("image 必须是 PNG/JPEG data URL")
	}
	clean := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, match[2])
	data, err := base64.StdEncoding.DecodeString(clean)
	if err != nil {
		return OcrResult{}, errors.New("image 必须是 PNG/JPEG data URL")
	}
	result, err := o.manager().Recognize(ctx, data, "image/"+match[1], ocr.PriorityNormal)
	if err != nil {
		return OcrResult{}, err
	}
	return mapOcrResult(result), nil
}
