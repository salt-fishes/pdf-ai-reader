package main

import (
	"context"
	"strings"
	"testing"

	"wenshu/internal/ocr"
)

func TestRecognizeDataURLRejectsBadInput(t *testing.T) {
	o := &Ocr{}
	for _, input := range []string{
		"",
		"not a data url",
		"data:text/plain;base64,SGVsbG8=",
		"data:image/gif;base64,SGVsbG8=",
		"data:image/png;base64,!!!!",
	} {
		_, err := o.RecognizeDataURL(context.Background(), input)
		if err == nil || err.Error() != "image 必须是 PNG/JPEG data URL" {
			t.Errorf("RecognizeDataURL(%q) error = %v", input, err)
		}
	}
}

func TestMapOcrStatusCopiesPointersAndLists(t *testing.T) {
	msg := "boom"
	phase := "runtime"
	src := ocr.StatusInfo{
		Installed:       true,
		Ready:           true,
		Downloading:     true,
		Downloaded:      5,
		Total:           10,
		Progress:        0.5,
		Model:           "PP-OCRv6 tiny",
		ActiveModel:     ocr.ModelTiny,
		Error:           &msg,
		Dir:             `C:\data\ocr-models\ppocrv6`,
		Busy:            true,
		Queued:          2,
		Phase:           &phase,
		AvailableModels: []ocr.ModelInfo{{ID: ocr.ModelTiny, Label: "PP-OCRv6 tiny", Speed: "fast", ApproxBytes: 6_270_385, Installed: true, Progress: 1}},
		InstalledModels: []ocr.ModelID{ocr.ModelTiny},
		Runtime: ocr.RuntimeInfo{
			Installed:    false,
			Downloading:  true,
			Downloaded:   3,
			Total:        12_000_000,
			Progress:     0.25,
			ApproxBytes:  12_000_000,
			Downloadable: true,
			Error:        &msg,
		},
	}
	got := mapOcrStatus(src)
	msg = "changed"
	phase = "model"
	if got.Error == nil || *got.Error != "boom" || got.Runtime.Error == nil || *got.Runtime.Error != "boom" {
		t.Fatalf("error pointers not copied: %v %v", got.Error, got.Runtime.Error)
	}
	if got.Phase == nil || *got.Phase != OcrPhaseRuntime {
		t.Fatalf("phase = %v", got.Phase)
	}
	if len(got.AvailableModels) != 1 || got.AvailableModels[0].ID != OcrModelTiny || got.AvailableModels[0].Speed != OcrSpeedFast {
		t.Fatalf("available = %+v", got.AvailableModels)
	}
	if len(got.InstalledModels) != 1 || got.InstalledModels[0] != OcrModelTiny {
		t.Fatalf("installed = %+v", got.InstalledModels)
	}
	if got.Runtime.Downloadable != true || got.Runtime.ApproxBytes != 12_000_000 || got.Busy != true || got.Queued != 2 {
		t.Fatalf("status = %+v", got)
	}
	if !strings.HasPrefix(got.Dir, `C:\data`) {
		t.Fatalf("dir = %q", got.Dir)
	}
}

func TestMapOcrSourceFiles(t *testing.T) {
	base := "https://mirror.example.com/ppocrv6"
	got := mapOcrSource(ocr.SourceInfo{
		CustomBaseURL:  &base,
		DefaultBaseURL: "https://github.com/GreatV/oar-ocr/releases/download/v0.7.0",
		OfficialBaseURLs: ocr.OfficialBaseURLs{
			Tiny:   "https://github.com/GreatV/oar-ocr/releases/download/v0.7.0",
			Small:  "https://huggingface.co/snowfluke/ppu-paddle-ocr-models/resolve/main",
			Medium: "https://huggingface.co/snowfluke/ppu-paddle-ocr-models/resolve/main",
		},
		Models: []ocr.SourceModelInfo{{
			ID:    ocr.ModelTiny,
			Label: "PP-OCRv6 tiny",
			Files: []ocr.SourceFileInfo{{Name: "det.onnx", URL: base + "/pp-ocrv6_tiny_det.onnx", Bytes: 1_780_590}},
		}},
	})
	if got.CustomBaseURL == nil || *got.CustomBaseURL != base {
		t.Fatalf("custom = %v", got.CustomBaseURL)
	}
	if len(got.Models) != 1 || len(got.Models[0].Files) != 1 || got.Models[0].Files[0].URL != base+"/pp-ocrv6_tiny_det.onnx" {
		t.Fatalf("models = %+v", got.Models)
	}
	test := mapOcrSourceTest(ocr.SourceTest{BaseURL: base, OK: true, Files: []ocr.SourceProbe{{Name: "det.onnx", OK: true, Status: 200, Bytes: 10}}})
	if !test.OK || len(test.Files) != 1 || test.Files[0].Bytes != 10 {
		t.Fatalf("test = %+v", test)
	}
}
