package ocr

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func testBundledFS() fs.FS {
	return os.DirFS(filepath.Join("..", "..", "resources", "ocr-models"))
}

func newTestManager(t *testing.T, cfg Config) *Manager {
	t.Helper()
	if cfg.DataDir == "" {
		cfg.DataDir = t.TempDir()
	}
	if cfg.AppVersion == "" {
		cfg.AppVersion = "0.15.0"
	}
	if cfg.Bundled == nil {
		cfg.Bundled = testBundledFS()
	}
	m := NewManager(cfg)
	t.Cleanup(m.Close)
	return m
}

func TestStatusInitial(t *testing.T) {
	m := newTestManager(t, Config{})
	status := m.Status()
	if !status.Installed || status.Ready || status.Busy || status.Queued != 0 {
		t.Fatalf("unexpected flags: %+v", status)
	}
	if status.ActiveModel != ModelTiny || status.Model != "PP-OCRv6 tiny" {
		t.Fatalf("active model = %v %q", status.ActiveModel, status.Model)
	}
	if len(status.AvailableModels) != 3 || len(status.InstalledModels) != 1 || status.InstalledModels[0] != ModelTiny {
		t.Fatalf("models = %+v installed=%v", status.AvailableModels, status.InstalledModels)
	}
	tiny := status.AvailableModels[0]
	if !tiny.Installed || tiny.Downloading || tiny.Progress != 1 || tiny.ApproxBytes != 6_270_385 {
		t.Fatalf("tiny = %+v", tiny)
	}
	small := status.AvailableModels[1]
	if small.Installed || small.Downloading || small.Progress != 0 {
		t.Fatalf("small = %+v", small)
	}
	if status.Downloaded != 6_270_385 || status.Total != 6_270_385 || status.Progress != 1 {
		t.Fatalf("progress = %d/%d %v", status.Downloaded, status.Total, status.Progress)
	}
	if status.Runtime.Installed || status.Runtime.Downloading || !status.Runtime.Downloadable || status.Runtime.Error != nil {
		t.Fatalf("runtime = %+v", status.Runtime)
	}
	if status.Error != nil || status.Phase != nil || status.Downloading {
		t.Fatalf("unexpected error/phase: %+v", status)
	}
	if filepath.Base(status.Dir) != "ppocrv6" {
		t.Fatalf("dir = %q", status.Dir)
	}
}

func TestSourceNormalizeSaveResetAndTest(t *testing.T) {
	if _, err := normalizeSourceURL("not a url"); err == nil || err.Error() != "下载源必须是完整的 http(s) 地址" {
		t.Fatalf("invalid url error = %v", err)
	}
	if _, err := normalizeSourceURL("ftp://example.com/models"); err == nil || err.Error() != "下载源只支持 http 或 https" {
		t.Fatalf("ftp error = %v", err)
	}
	if _, err := normalizeSourceURL("https://user:pass@example.com"); err == nil || err.Error() != "下载源不能包含账号密码" {
		t.Fatalf("credentials error = %v", err)
	}

	var mu sync.Mutex
	files := map[string]int{
		"/pp-ocrv6_tiny_det.onnx": 1_780_590,
		"/pp-ocrv6_tiny_rec.onnx": 4_462_639,
		"/ppocrv6_tiny_dict.txt":  27_156,
	}
	htmlMode := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n, ok := files[r.URL.Path]
		html := htmlMode
		mu.Unlock()
		if r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if html {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			return
		}
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(n))
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	dir := t.TempDir()
	m := newTestManager(t, Config{DataDir: dir})
	info, err := m.SaveSource(server.URL + "/")
	if err != nil {
		t.Fatalf("SaveSource: %v", err)
	}
	if info.CustomBaseURL == nil || *info.CustomBaseURL != server.URL {
		t.Fatalf("custom base = %v", info.CustomBaseURL)
	}
	for _, model := range info.Models {
		for _, f := range model.Files {
			if !strings.HasPrefix(f.URL, server.URL+"/") {
				t.Errorf("file url = %q", f.URL)
			}
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "ocr-source.json"))
	if err != nil {
		t.Fatalf("read source file: %v", err)
	}
	var saved struct {
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal(raw, &saved); err != nil || saved.BaseURL != server.URL {
		t.Fatalf("saved source = %q (%v)", raw, err)
	}

	// A new manager must pick the saved mirror back up.
	m2 := newTestManager(t, Config{DataDir: dir})
	if got := m2.Source().CustomBaseURL; got == nil || *got != server.URL {
		t.Fatalf("reloaded custom base = %v", got)
	}
	m2.Close()

	result, err := m.TestSource(server.URL, ModelTiny)
	if err != nil {
		t.Fatalf("TestSource: %v", err)
	}
	if !result.OK || len(result.Files) != 3 {
		t.Fatalf("test result = %+v", result)
	}
	if result.Files[0].Name != "ppocrv6/det.onnx" || result.Files[0].Bytes != 1_780_590 || result.Files[0].Status != 200 {
		t.Fatalf("probe = %+v", result.Files[0])
	}

	mu.Lock()
	htmlMode = true
	mu.Unlock()
	result, err = m.TestSource(server.URL, ModelTiny)
	if err != nil {
		t.Fatalf("TestSource html: %v", err)
	}
	if result.OK || result.Files[0].Error != "返回网页而不是模型文件" {
		t.Fatalf("html probe = %+v", result.Files[0])
	}

	mu.Lock()
	htmlMode = false
	delete(files, "/ppocrv6_tiny_dict.txt")
	mu.Unlock()
	result, _ = m.TestSource(server.URL, ModelTiny)
	if result.OK || result.Files[2].Error != "HTTP 404" {
		t.Fatalf("missing probe = %+v", result.Files[2])
	}

	reset, err := m.ResetSource()
	if err != nil || reset.CustomBaseURL != nil {
		t.Fatalf("reset = %+v, %v", reset, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ocr-source.json")); !os.IsNotExist(err) {
		t.Fatalf("source file still exists: %v", err)
	}
	if _, err := m.TestSource("bad", ModelTiny); err == nil {
		t.Fatal("expected invalid source error")
	}
	if _, err := m.SetModel("v9"); err == nil || err.Error() != "未知的 OCR 模型" {
		t.Fatalf("invalid model error = %v", err)
	}
}

func randomPayload(t *testing.T, n int) []byte {
	t.Helper()
	data := make([]byte, n)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	return data
}

func buildTestPack(t *testing.T, payload []byte) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("onnxruntime.dll")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:])
}

func TestRuntimeAndModelInstall(t *testing.T) {
	payload := randomPayload(t, 1_200_000)
	pack, packHash := buildTestPack(t, payload)
	modelFiles := map[string][]byte{
		"/detection/ort/PP-OCRv6_small_det.ort":   bytes.Repeat([]byte{1}, 4096),
		"/recognition/ort/PP-OCRv6_small_rec.ort": bytes.Repeat([]byte{2}, 8192),
		"/recognition/ppocrv6_dict.txt":           bytes.Repeat([]byte("字\n"), 2048),
	}
	var mu sync.Mutex
	requested := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requested = append(requested, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/wenshu-ocr-v0.15.0-win-x64.zip":
			w.Header().Set("Content-Length", fmt.Sprint(len(pack)))
			_, _ = w.Write(pack)
		case "/SHA256SUMS.txt":
			fmt.Fprintf(w, "%s *wenshu-ocr-v0.15.0-win-x64.zip\n%s  other.zip\n", packHash, strings.Repeat("a", 64))
		default:
			data, ok := modelFiles[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", fmt.Sprint(len(data)))
			_, _ = w.Write(data)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	m := newTestManager(t, Config{
		DataDir:         dir,
		PackVersion:     "0.15.0",
		PackURL:         server.URL + "/wenshu-ocr-v0.15.0-win-x64.zip",
		PackChecksumURL: server.URL + "/SHA256SUMS.txt",
	})
	if _, err := m.SaveSource(server.URL); err != nil {
		t.Fatal(err)
	}
	if err := m.Install(ModelSmall); err != nil {
		t.Fatalf("Install: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		status := m.Status()
		small := status.AvailableModels[1]
		if status.Runtime.Installed && small.Installed && !small.Downloading && !status.Downloading {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("install did not finish: %+v", m.Status())
		}
		time.Sleep(20 * time.Millisecond)
	}
	status := m.Status()
	if !status.Runtime.Installed || status.Runtime.Progress != 1 || status.Runtime.Error != nil {
		t.Fatalf("runtime status = %+v", status.Runtime)
	}
	if status.InstalledModels[1] != ModelSmall {
		t.Fatalf("installed models = %v", status.InstalledModels)
	}
	runtimeRoot := filepath.Join(dir, "ocr-runtime")
	if !rootIsReady(runtimeRoot) {
		t.Fatalf("runtime root not ready: %s", runtimeRoot)
	}
	gotDLL, err := os.ReadFile(filepath.Join(runtimeRoot, "onnxruntime.dll"))
	if err != nil || !bytes.Equal(gotDLL, payload) {
		t.Fatalf("extracted dll mismatch: %v", err)
	}
	marker, _ := os.ReadFile(filepath.Join(runtimeRoot, runtimeMarker))
	if !runtimeMarkerAcceptable(marker) {
		t.Fatalf("marker = %s", marker)
	}
	savedNames := map[string]string{
		"/detection/ort/PP-OCRv6_small_det.ort":   "det.ort",
		"/recognition/ort/PP-OCRv6_small_rec.ort": "rec.ort",
		"/recognition/ppocrv6_dict.txt":           "dict.txt",
	}
	for rel, want := range modelFiles {
		target := filepath.Join(dir, "ocr-models", "ppocrv6-small", savedNames[rel])
		got, err := os.ReadFile(target)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("model file %s mismatch: %v", target, err)
		}
	}
	// The active model is still tiny; switching to small sees it installed.
	switched, err := m.SetModel(ModelSmall)
	if err != nil || !switched.Installed || switched.ActiveModel != ModelSmall {
		t.Fatalf("switch to small: %+v, %v", switched, err)
	}
	switched, _ = m.SetModel(ModelTiny)
	if !switched.Installed || switched.ActiveModel != ModelTiny {
		t.Fatalf("switch to tiny: %+v", switched)
	}
	mu.Lock()
	for _, path := range requested {
		if strings.Contains(path, "tiny") {
			t.Errorf("tiny model should not be downloaded: %s", path)
		}
	}
	mu.Unlock()
}

func TestTinyInstallOnlyDownloadsRuntime(t *testing.T) {
	payload := randomPayload(t, 1_100_000)
	pack, packHash := buildTestPack(t, payload)
	var mu sync.Mutex
	hits := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/pack.zip":
			_, _ = w.Write(pack)
		case "/sums.txt":
			fmt.Fprintf(w, "%s  pack.zip\n", packHash)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	m := newTestManager(t, Config{
		DataDir:         t.TempDir(),
		PackVersion:     "0.15.0",
		PackURL:         server.URL + "/pack.zip",
		PackChecksumURL: server.URL + "/sums.txt",
	})
	if err := m.Install(ModelTiny); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		s := m.Status()
		if s.Runtime.Installed && !s.Downloading && !s.Runtime.Downloading {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("runtime install did not finish: %+v", s)
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	for _, hit := range hits {
		if hit != "/pack.zip" && hit != "/sums.txt" {
			t.Errorf("unexpected request %s", hit)
		}
	}
	mu.Unlock()
}

func TestRuntimeChecksumFailure(t *testing.T) {
	payload := randomPayload(t, 1_050_000)
	pack, _ := buildTestPack(t, payload)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pack.zip":
			_, _ = w.Write(pack)
		case "/sums.txt":
			fmt.Fprintf(w, "%s  pack.zip\n", strings.Repeat("b", 64))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	m := newTestManager(t, Config{
		DataDir:         t.TempDir(),
		PackVersion:     "0.15.0",
		PackURL:         server.URL + "/pack.zip",
		PackChecksumURL: server.URL + "/sums.txt",
	})
	if err := m.Repair(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		s := m.Status()
		if !s.Runtime.Downloading && !s.Downloading && s.Runtime.Error != nil {
			if !strings.Contains(*s.Runtime.Error, "校验失败") {
				t.Fatalf("unexpected error: %s", *s.Runtime.Error)
			}
			if s.Error == nil || *s.Error != *s.Runtime.Error {
				t.Fatalf("status error = %v", s.Error)
			}
			if s.Runtime.Installed {
				t.Fatal("runtime should not be installed")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("repair did not finish: %+v", m.Status())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestRuntimeRejectsBadArchivePath(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("../evil.txt")
	_, _ = w.Write([]byte("x"))
	_ = zw.Close()
	archive := filepath.Join(t.TempDir(), "pack.zip")
	if err := os.WriteFile(archive, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	staging := t.TempDir()
	err := extractPack(archive, staging)
	if err == nil || !strings.Contains(err.Error(), "非法路径") {
		t.Fatalf("extractPack error = %v", err)
	}
}

func writeFakeRuntime(t *testing.T, dir, dllSource string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "onnxruntime.dll")
	if err := os.Link(dllSource, dst); err != nil {
		raw, readErr := os.ReadFile(dllSource)
		if readErr != nil {
			t.Fatalf("read dll: %v", readErr)
		}
		if err := os.WriteFile(dst, raw, 0o644); err != nil {
			t.Fatalf("copy dll: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, runtimeMarker), []byte(`{"format":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRecognizeThroughManager(t *testing.T) {
	dll := testDLL(t)
	dir := t.TempDir()
	runtimeDir := filepath.Join(dir, "ocr-runtime")
	writeFakeRuntime(t, runtimeDir, dll)
	m := newTestManager(t, Config{DataDir: dir, RuntimeDir: runtimeDir})
	status := m.Status()
	if !status.Runtime.Installed || status.Downloading {
		t.Fatalf("runtime status = %+v", status.Runtime)
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "tests", "fixtures", "scanned-page.png"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := m.Recognize(ctx, raw, "image/png", PriorityNormal)
	if err != nil {
		t.Fatalf("Recognize: %v", err)
	}
	if len(res.Lines) != 9 || !strings.Contains(res.Text, "附录：扫描页示例") {
		t.Fatalf("result lines=%d text=%q", len(res.Lines), res.Text)
	}
	if st := m.Status(); !st.Ready || st.Busy {
		t.Fatalf("status after recognize: ready=%v busy=%v", st.Ready, st.Busy)
	}

	// Cancel a queued job while another recognition is running.
	type outcome struct {
		res Result
		err error
	}
	first := make(chan outcome, 1)
	go func() {
		r, err := m.Recognize(context.Background(), raw, "image/png", PriorityLow)
		first <- outcome{r, err}
	}()
	busyDeadline := time.Now().Add(5 * time.Second)
	for {
		if m.Status().Busy {
			break
		}
		if time.Now().After(busyDeadline) {
			t.Fatal("worker never became busy")
		}
		time.Sleep(5 * time.Millisecond)
	}
	queuedCtx, queuedCancel := context.WithCancel(context.Background())
	secondDone := make(chan error, 1)
	go func() {
		_, err := m.Recognize(queuedCtx, raw, "image/png", PriorityHigh)
		secondDone <- err
	}()
	time.Sleep(30 * time.Millisecond)
	queuedCancel()
	select {
	case err := <-secondDone:
		if err == nil || err.Error() != "OCR 请求已取消" {
			t.Fatalf("queued cancel error = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("queued job was not cancelled")
	}
	select {
	case out := <-first:
		if out.err != nil || len(out.res.Lines) != 9 {
			t.Fatalf("first job = %v err=%v", len(out.res.Lines), out.err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("first job timed out")
	}

	switched, err := m.SetModel(ModelSmall)
	if err != nil || switched.Installed || switched.ActiveModel != ModelSmall {
		t.Fatalf("switch to uninstalled small: %+v %v", switched, err)
	}
	if _, err := m.Recognize(context.Background(), raw, "image/png", PriorityNormal); err == nil || err.Error() != "OCR 模型尚未下载" {
		t.Fatalf("recognize uninstalled model error = %v", err)
	}
	if _, err := m.SetModel(ModelTiny); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Recognize(context.Background(), raw[:10], "image/png", PriorityNormal); err == nil || err.Error() != "图片数据为空" {
		t.Fatalf("tiny image error = %v", err)
	}
}
