package ort

import (
	"os"
	"path/filepath"
	"testing"
)

func testDLL(t *testing.T) string {
	t.Helper()
	candidates := []string{
		os.Getenv("WENSHU_ORT_DLL"),
		filepath.Join("..", "..", "node_modules", "onnxruntime-node", "bin", "napi-v6", "win32", "x64", "onnxruntime.dll"),
	}
	for _, path := range candidates {
		if path == "" {
			continue
		}
		if info, err := os.Stat(path); err == nil && info.Size() > 0 {
			raw, err := filepath.Abs(path)
			if err == nil {
				return raw
			}
			return path
		}
	}
	t.Skip("onnxruntime.dll not found; set WENSHU_ORT_DLL to run this test")
	return ""
}

func TestLoadAndTinyModels(t *testing.T) {
	lib, err := Load(testDLL(t))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	defer lib.Close()
	if lib.Version() == "" {
		t.Fatalf("empty runtime version")
	}
	modelDir := filepath.Join("..", "..", "resources", "ocr-models", "ppocrv6")
	for _, tc := range []struct {
		file     string
		inShape  int
		outShape int
	}{
		{"det.onnx", 4, 4},
		{"rec.onnx", 4, 3},
	} {
		s, err := lib.NewSession(filepath.Join(modelDir, tc.file), SessionOptions{})
		if err != nil {
			t.Fatalf("NewSession(%s): %v", tc.file, err)
		}
		if s.InputName != "x" {
			t.Errorf("%s input name = %q, want x", tc.file, s.InputName)
		}
		if len(s.InputShape) != tc.inShape {
			t.Errorf("%s input shape = %v, want %d dims", tc.file, s.InputShape, tc.inShape)
		}
		if len(s.OutputShape) != tc.outShape {
			t.Errorf("%s output shape = %v, want %d dims", tc.file, s.OutputShape, tc.outShape)
		}
		if err := s.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}
}
