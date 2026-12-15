package ocr

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// OCR runtime pack layout. The runtime holds the Windows x64 CPU build of
// ONNX Runtime; all OCR code lives in the Go binary.
const (
	runtimeFormat      = 1
	runtimeApproxBytes = int64(12_000_000)
	maxPackBytes       = int64(200 * 1024 * 1024)
	runtimeMarker      = "runtime.json"
	releaseRoot        = "https://github.com/salt-fishes/pdf-ai-reader/releases/download"
)

type runtimeState struct {
	active     bool
	downloaded int64
	total      int64
	error      *string
}

var checksumLineRe = regexp.MustCompile(`^([a-fA-F0-9]{64})\s+\*?(.+)$`)

func (m *Manager) runtimeAssetName() string {
	if m.packVersion == "" {
		return ""
	}
	return fmt.Sprintf("wenshu-ocr-v%s-win-x64.zip", m.packVersion)
}

func (m *Manager) legacyRuntimeAssetName() string {
	if m.packVersion == "" {
		return ""
	}
	return fmt.Sprintf("paper-reader-ocr-v%s-win-x64.zip", m.packVersion)
}

func (m *Manager) runtimeAssetNames() []string {
	names := make([]string, 0, 2)
	seen := map[string]bool{}
	for _, name := range []string{m.runtimeAssetName(), m.legacyRuntimeAssetName()} {
		if name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	return names
}

func (m *Manager) packFileName() string {
	raw := m.packURL
	if raw == "" {
		return m.runtimeAssetName()
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return m.runtimeAssetName()
	}
	parts := strings.Split(strings.TrimRight(parsed.Path, "/"), "/")
	if len(parts) == 0 || parts[len(parts)-1] == "" {
		return m.runtimeAssetName()
	}
	return parts[len(parts)-1]
}

func (m *Manager) runtimeCandidates() []string {
	if m.preferredRoot == "" {
		return nil
	}
	roots := []string{m.preferredRoot}
	if m.fallbackRoot != "" && m.fallbackRoot != m.preferredRoot {
		roots = append(roots, m.fallbackRoot)
	}
	return roots
}

func runtimeMarkerAcceptable(data []byte) bool {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil || raw == nil {
		return false
	}
	if v, ok := raw["format"]; ok {
		if f, ok := v.(float64); ok {
			return f == runtimeFormat
		}
	}
	if v, ok := raw["version"].(string); ok {
		return strings.TrimSpace(v) != ""
	}
	return false
}

func rootIsReady(root string) bool {
	if root == "" {
		return false
	}
	marker, err := os.ReadFile(filepath.Join(root, runtimeMarker))
	if err != nil || !runtimeMarkerAcceptable(marker) {
		return false
	}
	return fileSize(filepath.Join(root, "onnxruntime.dll")) > 0
}

func (m *Manager) resolveRuntimeRoot() string {
	for _, root := range m.runtimeCandidates() {
		if rootIsReady(root) {
			return root
		}
	}
	return ""
}

func (m *Manager) runtimeInstalledNow() bool {
	return m.resolveRuntimeRoot() != ""
}

func (m *Manager) runtimeInfoLocked() RuntimeInfo {
	installed := m.resolveRuntimeRoot() != ""
	info := RuntimeInfo{
		Installed:    installed,
		ApproxBytes:  runtimeApproxBytes,
		Downloadable: m.packURL != "" && m.checksumURL != "",
		Error:        m.runtimeState.error,
	}
	st := m.runtimeState
	if st.active {
		info.Downloading = true
		info.Downloaded = st.downloaded
		info.Total = st.total
		if st.total > 0 {
			info.Progress = math.Min(1, float64(st.downloaded)/float64(st.total))
		}
	} else if installed {
		info.Progress = 1
	}
	return info
}

func parseChecksum(text, fileName string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		match := checksumLineRe.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		nameField := strings.TrimSpace(match[2])
		if idx := strings.LastIndexAny(nameField, `/\`); idx >= 0 {
			nameField = nameField[idx+1:]
		}
		if nameField == fileName {
			return strings.ToLower(match[1])
		}
	}
	return ""
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (m *Manager) beginInstallRuntime(force bool) (<-chan struct{}, error) {
	m.mu.Lock()
	if m.runtimeInstalling {
		ch := m.runtimeDone
		m.mu.Unlock()
		return ch, nil
	}
	if !force && m.resolveRuntimeRoot() != "" {
		m.mu.Unlock()
		return nil, nil
	}
	ch := make(chan struct{})
	m.runtimeInstalling = true
	m.runtimeDone = ch
	m.runtimeLastErr = nil
	m.runtimeState.active = true
	m.runtimeState.downloaded = 0
	m.runtimeState.total = runtimeApproxBytes
	m.runtimeState.error = nil
	m.mu.Unlock()

	go func() {
		if force {
			m.shutdownWorker()
		}
		err := m.doInstallRuntime(force)
		m.mu.Lock()
		m.runtimeState.active = false
		if err != nil {
			msg := err.Error()
			m.runtimeState.error = &msg
		} else {
			m.runtimeState.error = nil
			m.runtimeState.downloaded = m.runtimeState.total
		}
		m.runtimeLastErr = err
		m.runtimeInstalling = false
		close(ch)
		m.mu.Unlock()
	}()
	return ch, nil
}

func (m *Manager) ensureRuntime(force bool) error {
	ch, err := m.beginInstallRuntime(force)
	if err != nil {
		return err
	}
	if ch == nil {
		return nil
	}
	<-ch
	m.mu.Lock()
	err = m.runtimeLastErr
	m.mu.Unlock()
	return err
}

func (m *Manager) setRuntimeProgress(downloaded int64) {
	m.mu.Lock()
	m.runtimeState.downloaded = downloaded
	m.mu.Unlock()
}

func (m *Manager) setRuntimeTotal(total int64) {
	m.mu.Lock()
	m.runtimeState.total = total
	m.mu.Unlock()
}

func (m *Manager) doInstallRuntime(force bool) error {
	if !force && m.runtimeInstalledNow() {
		return nil
	}
	if m.preferredRoot == "" {
		return errors.New("当前运行方式没有配置 OCR 组件目录")
	}
	if m.packURL == "" || m.checksumURL == "" {
		return errors.New("此构建没有配置 OCR 组件下载源")
	}
	archive := filepath.Join(os.TempDir(), fmt.Sprintf("wenshu-ocr-%d.zip.part", os.Getpid()))
	_ = os.Remove(archive)
	defer func() {
		_ = os.Remove(archive)
		for _, root := range m.runtimeCandidates() {
			_ = os.RemoveAll(root + ".tmp")
		}
	}()
	if err := m.downloadPack(archive); err != nil {
		return err
	}
	expected, err := m.fetchChecksum()
	if err != nil {
		return err
	}
	actual, err := sha256File(archive)
	if err != nil {
		return err
	}
	if !strings.EqualFold(actual, expected) {
		return errors.New("OCR 组件校验失败，文件可能不完整，请重试")
	}
	var lastErr error
	for _, root := range m.runtimeCandidates() {
		if !force && rootIsReady(root) {
			return nil
		}
		if err := m.installInto(archive, root); err != nil {
			lastErr = err
			if !isPermissionError(err) {
				return err
			}
			continue
		}
		m.mu.Lock()
		if m.runtimeState.total > 0 {
			m.runtimeState.downloaded = m.runtimeState.total
		}
		m.mu.Unlock()
		return nil
	}
	if lastErr != nil {
		return lastErr
	}
	return errors.New("OCR 组件安装失败")
}

func (m *Manager) downloadPack(target string) error {
	if len(m.packURLs) == 0 {
		return errors.New("此构建没有配置 OCR 组件下载地址")
	}
	m.setRuntimeTotal(runtimeApproxBytes)
	lastStatus := 0
	var resp *http.Response
	var cancel context.CancelFunc
	for _, rawURL := range m.packURLs {
		ctx, c := context.WithTimeout(context.Background(), 15*time.Minute)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			c()
			lastStatus = 0
			if m.packURLFromEnv {
				break
			}
			continue
		}
		r, err := m.client.Do(req)
		if err != nil {
			c()
			lastStatus = 0
			if m.packURLFromEnv {
				break
			}
			continue
		}
		if r.StatusCode >= 200 && r.StatusCode < 300 {
			resp = r
			cancel = c
			m.downloadedAssetName = m.fileNameFromURL(rawURL)
			break
		}
		lastStatus = r.StatusCode
		r.Body.Close()
		c()
		if m.packURLFromEnv {
			break
		}
	}
	if resp == nil {
		if lastStatus == 404 {
			return errors.New("OCR 组件下载失败（404），该版本可能尚未上传组件包")
		}
		if lastStatus != 0 {
			return fmt.Errorf("OCR 组件下载失败（%d）", lastStatus)
		}
		return errors.New("无法连接 OCR 组件下载源，请检查网络或代理")
	}
	defer cancel()
	defer resp.Body.Close()
	length := resp.ContentLength
	if length > maxPackBytes {
		return errors.New("OCR 组件超过 200MB 上限")
	}
	if length > 0 {
		m.setRuntimeTotal(length)
	}
	file, err := os.Create(target)
	if err != nil {
		return err
	}
	buf := make([]byte, 64*1024)
	var received int64
	var copyErr error
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := file.Write(buf[:n]); err != nil {
				copyErr = err
				break
			}
			received += int64(n)
			m.setRuntimeProgress(received)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			copyErr = readErr
			break
		}
	}
	if closeErr := file.Close(); closeErr != nil && copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		return copyErr
	}
	m.setRuntimeProgress(received)
	if received < 1_000_000 {
		return errors.New("OCR 组件下载不完整")
	}
	return nil
}

func (m *Manager) fileNameFromURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return m.runtimeAssetName()
	}
	parts := strings.Split(strings.TrimRight(parsed.Path, "/"), "/")
	if len(parts) == 0 || parts[len(parts)-1] == "" {
		return m.runtimeAssetName()
	}
	return parts[len(parts)-1]
}

func (m *Manager) fetchChecksum() (string, error) {
	if m.checksumURL == "" {
		return "", errors.New("此构建没有配置 OCR 组件校验和地址")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.checksumURL, nil)
	if err != nil {
		return "", errors.New("无法获取 OCR 组件校验和，请检查网络或代理")
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return "", errors.New("无法获取 OCR 组件校验和，请检查网络或代理")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("无法获取 OCR 组件校验和（%d）", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", errors.New("无法获取 OCR 组件校验和，请检查网络或代理")
	}
	text := string(data)
	candidates := make([]string, 0, 4)
	seen := map[string]bool{}
	for _, name := range append([]string{m.downloadedAssetName, m.packFileName()}, m.runtimeAssetNames()...) {
		if name != "" && !seen[name] {
			seen[name] = true
			candidates = append(candidates, name)
		}
	}
	for _, name := range candidates {
		if expected := parseChecksum(text, name); expected != "" {
			return expected, nil
		}
	}
	return "", errors.New("校验和文件中没有 OCR 组件，拒绝安装")
}

func writeFileRetry(path string, data []byte) error {
	for attempt := 0; ; attempt++ {
		err := os.WriteFile(path, data, 0o644)
		if err == nil {
			return err
		}
		if attempt >= 3 || !isPermissionError(err) {
			return err
		}
		time.Sleep(time.Duration(200*(attempt+1)) * time.Millisecond)
	}
}

func extractPack(archivePath, staging string) error {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("无法打开 OCR 组件包：%w", err)
	}
	defer reader.Close()
	root, err := filepath.Abs(staging)
	if err != nil {
		return err
	}
	for _, entry := range reader.File {
		name := strings.ReplaceAll(entry.Name, `\`, "/")
		rawParts := strings.Split(name, "/")
		parts := make([]string, 0, len(rawParts))
		for _, part := range rawParts {
			if part == "" || part == "." {
				continue
			}
			if part == ".." {
				return errors.New("OCR 组件包包含非法路径")
			}
			parts = append(parts, part)
		}
		if len(parts) == 0 {
			return errors.New("OCR 组件包包含非法路径")
		}
		target := filepath.Join(append([]string{root}, parts...)...)
		rel, err := filepath.Rel(root, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return errors.New("OCR 组件包包含非法路径")
		}
		if entry.FileInfo().IsDir() || strings.HasSuffix(entry.Name, "/") {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("写入 OCR 组件失败：%w", err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("写入 OCR 组件失败：%w", err)
		}
		rc, err := entry.Open()
		if err != nil {
			return fmt.Errorf("读取 OCR 组件包失败：%w", err)
		}
		data, readErr := io.ReadAll(rc)
		rc.Close()
		if readErr != nil {
			return fmt.Errorf("读取 OCR 组件包失败：%w", readErr)
		}
		if err := writeFileRetry(target, data); err != nil {
			return fmt.Errorf("写入 OCR 组件失败：%w", err)
		}
	}
	return nil
}

type runtimeMarkerFile struct {
	Format      int    `json:"format"`
	PackVersion string `json:"packVersion"`
	InstalledAt string `json:"installedAt"`
	Go          string `json:"go,omitempty"`
}

func (m *Manager) installInto(archivePath, root string) error {
	staging := root + ".tmp"
	if err := os.MkdirAll(filepath.Dir(root), 0o755); err != nil {
		return fmt.Errorf("无法创建 OCR 组件目录：%w", err)
	}
	_ = os.RemoveAll(staging)
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return fmt.Errorf("无法创建 OCR 组件目录：%w", err)
	}
	if err := extractPack(archivePath, staging); err != nil {
		return err
	}
	if fileSize(filepath.Join(staging, "onnxruntime.dll")) == 0 {
		return errors.New("OCR 组件包结构不正确")
	}
	marker, err := json.MarshalIndent(runtimeMarkerFile{
		Format:      runtimeFormat,
		PackVersion: m.packVersion,
		InstalledAt: time.Now().UTC().Format(time.RFC3339),
		Go:          runtime.Version(),
	}, "", "  ")
	if err != nil {
		return err
	}
	marker = append(marker, '\n')
	if err := writeFileRetry(filepath.Join(staging, runtimeMarker), marker); err != nil {
		return fmt.Errorf("写入 OCR 组件失败：%w", err)
	}
	// A loaded onnxruntime.dll pins the old file on Windows, but its folder
	// can still be renamed. Move the old tree aside, put the new one in
	// place, and clean the old tree now or on the next launch.
	var backup string
	if _, err := os.Stat(root); err == nil {
		backup = fmt.Sprintf("%s.old-%d", root, time.Now().UnixNano())
		if err := os.Rename(root, backup); err != nil {
			return fmt.Errorf("无法替换 OCR 组件：%w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(staging, root); err != nil {
		if backup != "" {
			_ = os.Rename(backup, root)
		}
		return fmt.Errorf("无法替换 OCR 组件：%w", err)
	}
	if backup != "" {
		_ = os.RemoveAll(backup)
	}
	return nil
}

func (m *Manager) cleanupRuntimeLeftovers() {
	seen := map[string]bool{}
	for _, root := range m.runtimeCandidates() {
		parent := filepath.Dir(root)
		if seen[parent] {
			continue
		}
		seen[parent] = true
		entries, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		base := filepath.Base(root)
		for _, entry := range entries {
			name := entry.Name()
			if name == base+".tmp" || strings.HasPrefix(name, base+".old-") {
				_ = os.RemoveAll(filepath.Join(parent, name))
			}
		}
	}
}
