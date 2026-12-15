package ocr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestRecognizeScannedPage(t *testing.T) {
	modelDir := filepath.Join("..", "..", "resources", "ocr-models", "ppocrv6")
	started := time.Now()
	engine, err := Open(testDLL(t), ModelFiles{
		DetPath:  filepath.Join(modelDir, "det.onnx"),
		RecPath:  filepath.Join(modelDir, "rec.onnx"),
		DictPath: filepath.Join(modelDir, "dict.txt"),
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer engine.Close()
	raw, err := os.ReadFile(filepath.Join("..", "..", "tests", "fixtures", "scanned-page.png"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	result, err := engine.Recognize(raw, started)
	if err != nil {
		t.Fatalf("Recognize: %v", err)
	}
	if len(result.Lines) != 9 {
		t.Fatalf("lines = %d, want 9; text=%q", len(result.Lines), result.Text)
	}
	for _, want := range []string{"附录：扫描页示例", "这一页是图片，不含文字层", "图A-1扫描页只作为图片进入上下文"} {
		if !strings.Contains(result.Text, want) {
			t.Errorf("text missing %q:\n%s", want, result.Text)
		}
	}
	if result.Lines[0].Box.X != 110 || result.Lines[0].Box.Y != 132 {
		t.Errorf("first box = %+v, want x=110 y=132", result.Lines[0].Box)
	}
	if result.Ms <= 0 {
		t.Errorf("ms = %d, want > 0", result.Ms)
	}
	t.Logf("ms=%d lines=%d text=%q", result.Ms, len(result.Lines), result.Text)
}
