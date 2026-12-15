package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var htmlContentTypeRe = regexp.MustCompile(`(?i)text/html`)

// ModelID selects one of the PP-OCRv6 model triplets.
type ModelID string

const (
	ModelTiny   ModelID = "v6-tiny"
	ModelSmall  ModelID = "v6-small"
	ModelMedium ModelID = "v6-medium"
)

// Priority orders recognition jobs.
type Priority string

const (
	PriorityHigh   Priority = "high"
	PriorityNormal Priority = "normal"
	PriorityLow    Priority = "low"
)

// ModelInfo describes one downloadable OCR model.
type ModelInfo struct {
	ID          ModelID
	Label       string
	Speed       string
	Note        string
	ApproxBytes int64
	Installed   bool
	Downloading bool
	Progress    float64
}

// RuntimeInfo describes the optional ONNX Runtime pack.
type RuntimeInfo struct {
	Installed    bool
	Downloading  bool
	Downloaded   int64
	Total        int64
	Progress     float64
	ApproxBytes  int64
	Downloadable bool
	Error        *string
}

// StatusInfo is the combined OCR state polled by the settings page.
type StatusInfo struct {
	Installed       bool
	Ready           bool
	Downloading     bool
	Downloaded      int64
	Total           int64
	Progress        float64
	Model           string
	ActiveModel     ModelID
	AvailableModels []ModelInfo
	InstalledModels []ModelID
	Error           *string
	Dir             string
	Busy            bool
	Queued          int
	Runtime         RuntimeInfo
	Phase           *string
}

// SourceFileInfo is one file of a model triplet.
type SourceFileInfo struct {
	Name  string
	URL   string
	Bytes int64
}

// SourceModelInfo lists the files of one model.
type SourceModelInfo struct {
	ID    ModelID
	Label string
	Files []SourceFileInfo
}

// OfficialBaseURLs are the built-in mirror roots per model size.
type OfficialBaseURLs struct {
	Tiny   string
	Small  string
	Medium string
}

// SourceInfo describes the model download source settings.
type SourceInfo struct {
	CustomBaseURL    *string
	DefaultBaseURL   string
	OfficialBaseURLs OfficialBaseURLs
	Models           []SourceModelInfo
}

// SourceProbe is one probe result of a custom source test.
type SourceProbe struct {
	Name   string
	URL    string
	OK     bool
	Status int
	Bytes  int64
	Error  string
}

// SourceTest is the result of testing a model download source.
type SourceTest struct {
	BaseURL string
	Files   []SourceProbe
	OK      bool
}

type fileSpec struct {
	Name     string
	URL      string
	Relative string
	Bytes    int64
	Tolerant bool
	Exact    bool
}

type modelSpec struct {
	ID          ModelID
	Label       string
	Dir         string
	Speed       string
	Note        string
	ApproxBytes int64
	Files       [3]fileSpec // detection, recognition, dictionary
}

const (
	oarDefaultBase = "https://github.com/GreatV/oar-ocr/releases/download/v0.7.0"
	hfBase         = "https://huggingface.co/snowfluke/ppu-paddle-ocr-models/resolve/main"
	maxModelBytes  = 64 * 1024 * 1024
)

func buildModels(tinyBase string) map[ModelID]*modelSpec {
	tinyBase = strings.TrimRight(tinyBase, "/")
	return map[ModelID]*modelSpec{
		ModelTiny: {
			ID:          ModelTiny,
			Label:       "PP-OCRv6 tiny",
			Dir:         "ppocrv6",
			Speed:       "fast",
			Note:        "随桌面版分发，速度最快、内存最低，适合日常阅读。",
			ApproxBytes: 6_270_385,
			Files: [3]fileSpec{
				{Name: "det.onnx", URL: tinyBase + "/pp-ocrv6_tiny_det.onnx", Relative: "pp-ocrv6_tiny_det.onnx", Bytes: 1_780_590, Tolerant: true, Exact: true},
				{Name: "rec.onnx", URL: tinyBase + "/pp-ocrv6_tiny_rec.onnx", Relative: "pp-ocrv6_tiny_rec.onnx", Bytes: 4_462_639, Tolerant: true, Exact: true},
				{Name: "dict.txt", URL: tinyBase + "/ppocrv6_tiny_dict.txt", Relative: "ppocrv6_tiny_dict.txt", Bytes: 27_156, Tolerant: true, Exact: true},
			},
		},
		ModelSmall: {
			ID:          ModelSmall,
			Label:       "PP-OCRv6 small",
			Dir:         "ppocrv6-small",
			Speed:       "balanced",
			Note:        "按需下载，精度和速度平衡，适合表格、脚注较多的文档。",
			ApproxBytes: 12_000_000,
			Files: [3]fileSpec{
				{Name: "det.ort", URL: hfBase + "/detection/ort/PP-OCRv6_small_det.ort", Relative: "detection/ort/PP-OCRv6_small_det.ort", Bytes: 2_200_000},
				{Name: "rec.ort", URL: hfBase + "/recognition/ort/PP-OCRv6_small_rec.ort", Relative: "recognition/ort/PP-OCRv6_small_rec.ort", Bytes: 9_800_000},
				{Name: "dict.txt", URL: hfBase + "/recognition/ppocrv6_dict.txt", Relative: "recognition/ppocrv6_dict.txt", Bytes: 30_000},
			},
		},
		ModelMedium: {
			ID:          ModelMedium,
			Label:       "PP-OCRv6 medium",
			Dir:         "ppocrv6-medium",
			Speed:       "accurate",
			Note:        "按需下载，精度最高但更慢、更占内存，适合低质量扫描件。",
			ApproxBytes: 27_000_000,
			Files: [3]fileSpec{
				{Name: "det.ort", URL: hfBase + "/detection/ort/PP-OCRv6_medium_det.ort", Relative: "detection/ort/PP-OCRv6_medium_det.ort", Bytes: 4_600_000},
				{Name: "rec.ort", URL: hfBase + "/recognition/ort/PP-OCRv6_medium_rec.ort", Relative: "recognition/ort/PP-OCRv6_medium_rec.ort", Bytes: 22_000_000},
				{Name: "dict.txt", URL: hfBase + "/recognition/ppocrv6_dict.txt", Relative: "recognition/ppocrv6_dict.txt", Bytes: 30_000},
			},
		},
	}
}

var modelOrder = []ModelID{ModelTiny, ModelSmall, ModelMedium}

func isValidModelID(id ModelID) bool {
	return id == ModelTiny || id == ModelSmall || id == ModelMedium
}

func fileComplete(file fileSpec, size int64) bool {
	if size < 1024 {
		return false
	}
	if !file.Exact {
		return true
	}
	minimum := float64(file.Bytes) * 0.98
	if file.Tolerant {
		minimum = float64(file.Bytes) * 0.9
	}
	if float64(file.Bytes) < minimum {
		minimum = float64(file.Bytes)
	}
	return float64(size) >= minimum
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return 0
	}
	return info.Size()
}

// normalizeSourceURL validates a mirror root the same way the Node server did.
func normalizeSourceURL(value string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(value), "/")
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", errors.New("下载源必须是完整的 http(s) 地址")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", errors.New("下载源只支持 http 或 https")
	}
	if parsed.User != nil {
		return "", errors.New("下载源不能包含账号密码")
	}
	return trimmed, nil
}

func (m *Manager) sourceFilePath() string {
	if m.cfg.DataDir == "" {
		return ""
	}
	return filepath.Join(m.cfg.DataDir, "ocr-source.json")
}

func (m *Manager) loadCustomSource() *string {
	file := m.sourceFilePath()
	if file == "" {
		return nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var raw struct {
		BaseURL any `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(string(data), "\ufeff")), &raw); err != nil {
		return nil
	}
	value, ok := raw.BaseURL.(string)
	if !ok {
		return nil
	}
	normalized, err := normalizeSourceURL(value)
	if err != nil {
		return nil
	}
	return &normalized
}

func (m *Manager) modelFileURLLocked(id ModelID, file fileSpec) string {
	if m.customSource != nil {
		return *m.customSource + "/" + file.Relative
	}
	return file.URL
}

func (m *Manager) sourceInfoLocked() SourceInfo {
	var custom *string
	if m.customSource != nil {
		v := *m.customSource
		custom = &v
	}
	models := make([]SourceModelInfo, 0, len(modelOrder))
	for _, id := range modelOrder {
		spec := m.specs[id]
		files := make([]SourceFileInfo, 0, len(spec.Files))
		for _, file := range spec.Files {
			files = append(files, SourceFileInfo{
				Name:  file.Name,
				URL:   m.modelFileURLLocked(id, file),
				Bytes: file.Bytes,
			})
		}
		models = append(models, SourceModelInfo{ID: id, Label: spec.Label, Files: files})
	}
	return SourceInfo{
		CustomBaseURL:  custom,
		DefaultBaseURL: m.tinyBase,
		OfficialBaseURLs: OfficialBaseURLs{
			Tiny:   m.tinyBase,
			Small:  hfBase,
			Medium: hfBase,
		},
		Models: models,
	}
}

// Source returns the model download source configuration.
func (m *Manager) Source() SourceInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sourceInfoLocked()
}

// SaveSource validates and persists a custom model mirror root.
func (m *Manager) SaveSource(baseURL string) (SourceInfo, error) {
	normalized, err := normalizeSourceURL(baseURL)
	if err != nil {
		return SourceInfo{}, err
	}
	if file := m.sourceFilePath(); file != "" {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return SourceInfo{}, err
		}
		data, err := json.MarshalIndent(struct {
			BaseURL string `json:"baseUrl"`
		}{BaseURL: normalized}, "", "  ")
		if err != nil {
			return SourceInfo{}, err
		}
		data = append(data, '\n')
		if err := writeFileAtomic(file, data, 0o600); err != nil {
			return SourceInfo{}, err
		}
	}
	m.mu.Lock()
	m.customSource = &normalized
	info := m.sourceInfoLocked()
	m.mu.Unlock()
	return info, nil
}

// ResetSource restores the default model download source.
func (m *Manager) ResetSource() (SourceInfo, error) {
	if file := m.sourceFilePath(); file != "" {
		_ = os.Remove(file)
	}
	m.mu.Lock()
	m.customSource = nil
	info := m.sourceInfoLocked()
	m.mu.Unlock()
	return info, nil
}

// TestSource probes every file of a model through a mirror root.
func (m *Manager) TestSource(baseURL string, id ModelID) (SourceTest, error) {
	if !isValidModelID(id) {
		return SourceTest{}, errors.New("未知的 OCR 模型")
	}
	root, err := normalizeSourceURL(baseURL)
	if err != nil {
		return SourceTest{}, err
	}
	spec := m.specs[id]
	probes := make([]SourceProbe, len(spec.Files))
	type result struct {
		index int
		probe SourceProbe
	}
	ch := make(chan result, len(spec.Files))
	for i, file := range spec.Files {
		go func(index int, file fileSpec) {
			probe := m.probeFile(root+"/"+file.Relative, spec.Dir+"/"+file.Name)
			ch <- result{index: index, probe: probe}
		}(i, file)
	}
	for range spec.Files {
		r := <-ch
		probes[r.index] = r.probe
	}
	ok := true
	for _, p := range probes {
		if !p.OK {
			ok = false
			break
		}
	}
	return SourceTest{BaseURL: root, Files: probes, OK: ok}, nil
}

func (m *Manager) probeFile(rawURL, name string) SourceProbe {
	result := SourceProbe{Name: name, URL: rawURL}
	target := rawURL
	for redirects := 0; redirects <= 3; redirects++ {
		req, err := http.NewRequest(http.MethodHead, target, nil)
		if err != nil {
			result.Error = "无法连接下载源"
			return result
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		req = req.WithContext(ctx)
		resp, err := m.noRedirectClient.Do(req)
		if err != nil {
			cancel()
			result.Error = "无法连接下载源"
			return result
		}
		status := resp.StatusCode
		location := resp.Header.Get("Location")
		contentType := resp.Header.Get("Content-Type")
		contentLength := resp.ContentLength
		resp.Body.Close()
		cancel()
		if status >= 300 && status < 400 {
			if location == "" {
				result.Status = status
				result.Error = "重定向缺少目标"
				return result
			}
			if redirects == 3 {
				result.Status = status
				result.Error = "重定向超过 3 次"
				return result
			}
			base, err := url.Parse(target)
			if err != nil {
				result.Error = "无法连接下载源"
				return result
			}
			next, err := base.Parse(location)
			if err != nil {
				result.Error = "无法连接下载源"
				return result
			}
			target = next.String()
			continue
		}
		bytes := contentLength
		if bytes < 0 {
			bytes = 0
		}
		result.Status = status
		result.Bytes = bytes
		if status < 200 || status >= 300 {
			result.Error = fmt.Sprintf("HTTP %d", status)
			return result
		}
		if htmlContentTypeRe.MatchString(contentType) {
			result.Error = "返回网页而不是模型文件"
			return result
		}
		if bytes > maxModelBytes {
			result.Error = "文件超过 64MB 上限"
			return result
		}
		result.OK = true
		result.Error = ""
		return result
	}
	result.Error = "无法连接下载源"
	return result
}

func writeFileAtomic(path string, data []byte, mode fs.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".wenshu-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chmod(name, mode)
	return os.Rename(name, path)
}

func (m *Manager) installedFiles(id ModelID) (files [3]string, sizes [3]int64, ok bool) {
	spec := m.specs[id]
	if id == ModelTiny {
		if m.modelsRoot != "" {
			for _, dir := range []string{m.modelsRoot, filepath.Join(m.modelsRoot, spec.Dir)} {
				all := true
				for i, file := range spec.Files {
					target := filepath.Join(dir, file.Name)
					size := fileSize(target)
					if !fileComplete(file, size) {
						all = false
						break
					}
					files[i] = target
					sizes[i] = size
				}
				if all {
					return files, sizes, true
				}
			}
		}
		if m.cfg.Bundled != nil {
			all := true
			for i, file := range spec.Files {
				info, err := fs.Stat(m.cfg.Bundled, path.Join(spec.Dir, file.Name))
				if err != nil || info.IsDir() || !fileComplete(file, info.Size()) {
					all = false
					break
				}
				sizes[i] = info.Size()
			}
			if all {
				return files, sizes, true
			}
		}
		return files, sizes, false
	}
	dir := filepath.Join(m.modelsRoot, spec.Dir)
	all := true
	for i, file := range spec.Files {
		target := filepath.Join(dir, file.Name)
		size := fileSize(target)
		if !fileComplete(file, size) {
			all = false
			break
		}
		files[i] = target
		sizes[i] = size
	}
	return files, sizes, all
}

func (m *Manager) modelsInstalled(id ModelID) bool {
	if !isValidModelID(id) {
		return false
	}
	_, _, ok := m.installedFiles(id)
	return ok
}

func (m *Manager) installedBytes(id ModelID) int64 {
	spec := m.specs[id]
	_, sizes, _ := m.installedFiles(id)
	var total int64
	for i, file := range spec.Files {
		size := sizes[i]
		if size == 0 {
			// Partial files still contribute to progress.
			size = fileSize(filepath.Join(m.modelWritableDir(id), file.Name))
		}
		if size > file.Bytes {
			size = file.Bytes
		}
		if size > 0 {
			total += size
		}
	}
	return total
}

func (m *Manager) modelBytes(id ModelID) int64 {
	spec := m.specs[id]
	var total int64
	for _, file := range spec.Files {
		total += file.Bytes
	}
	return total
}

func (m *Manager) modelWritableDir(id ModelID) string {
	if m.modelsRoot == "" {
		return ""
	}
	return filepath.Join(m.modelsRoot, m.specs[id].Dir)
}

func (m *Manager) modelDirDisplay(id ModelID) string {
	spec := m.specs[id]
	local := m.modelWritableDir(id)
	if id == ModelTiny && m.modelsRoot != "" {
		// Legacy flat layout remains supported.
		_, _, ok := m.installedFilesAt(m.modelsRoot, spec)
		if ok {
			return m.modelsRoot
		}
		_, _, ok = m.installedFilesAt(local, spec)
		if ok {
			return local
		}
	}
	return local
}

func (m *Manager) installedFilesAt(dir string, spec *modelSpec) ([3]string, [3]int64, bool) {
	var files [3]string
	var sizes [3]int64
	all := true
	for i, file := range spec.Files {
		target := filepath.Join(dir, file.Name)
		size := fileSize(target)
		if !fileComplete(file, size) {
			all = false
			break
		}
		files[i] = target
		sizes[i] = size
	}
	return files, sizes, all
}
