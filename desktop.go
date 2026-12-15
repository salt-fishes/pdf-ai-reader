package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

const (
	appTitle         = "文疏 · PDF 阅读器"
	compareTitle     = "文疏 · 对比阅读"
	releasesAPI      = "https://api.github.com/repos/salt-fishes/pdf-ai-reader/releases/latest"
	releasesPage     = "https://github.com/salt-fishes/pdf-ai-reader/releases"
	titleBarHeightPx = 52
	paperBackground  = "#f6f3ed"
)

// openPdfEvent sends a PDF opened while the React app is already listening.
var openPdfEvent = mygo.NewEvent[DesktopPdfPayload]("openPdf")

// UpdateInfo describes the result of a manual update check.
type UpdateInfo struct {
	Current     string `json:"current"`
	Latest      string `json:"latest"`
	HasUpdate   bool   `json:"hasUpdate"`
	URL         string `json:"url"`
	Notes       string `json:"notes,omitempty"`
	PublishedAt string `json:"publishedAt,omitempty"`
}

// hiddenTestWindow lets E2E runs keep the production window off screen: a
// window created hidden still renders WebView2 content and exposes CDP.
func hiddenTestWindow() bool {
	return strings.TrimSpace(os.Getenv("WENSHU_E2E_HIDDEN")) == "1"
}

// Desktop exposes window and system integration to the page.
type Desktop struct {
	mu             sync.Mutex
	pending        *DesktopPdfPayload
	rendererReady  bool
	mainWindow     *mygo.Window
	compareWindows map[*mygo.Window]struct{}
}

func (d *Desktop) createMainWindow() {
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:           appTitle,
		Width:           1440,
		Height:          920,
		MinWidth:        1024,
		MinHeight:       700,
		TitleBarStyle:   mygo.TitleBarHidden,
		TitleBarHeight:  titleBarHeightPx,
		BackgroundColor: paperBackground,
		AutoHideMenuBar: true,
		Hidden:          hiddenTestWindow(),
		StateKey:        "main",
		URL:             "/",
	})
	d.mu.Lock()
	d.mainWindow = win
	d.rendererReady = false
	d.mu.Unlock()
	win.OnClosed(func() {
		d.mu.Lock()
		if d.mainWindow == win {
			d.mainWindow = nil
			d.rendererReady = false
		}
		d.mu.Unlock()
	})
}

func (d *Desktop) handleSecondInstance(_ []string, _ string) {
	d.mu.Lock()
	win := d.mainWindow
	d.mu.Unlock()
	if win == nil {
		d.createMainWindow()
		return
	}
	if win.IsMinimized() {
		win.Restore()
	}
	win.Focus()
}

// queuePdfFile reads a PDF on its own goroutine and either hands it to the
// waiting page through the openPdf event or keeps it for TakePendingPdf.
func (d *Desktop) queuePdfFile(path string) {
	payload, err := readPdfPayload(path)
	if err != nil {
		log.Printf("[pdf-open] %v", err)
		return
	}
	d.mu.Lock()
	if d.rendererReady && d.mainWindow != nil {
		win := d.mainWindow
		d.mu.Unlock()
		if err := openPdfEvent.Emit(win, payload); err == nil {
			return
		}
		d.mu.Lock()
	}
	d.pending = &payload
	d.mu.Unlock()
}

func (d *Desktop) handleOpenFile(path string) {
	go d.queuePdfFile(path)
}

// MarkRendererReady tells Go that the React listeners are attached.
func (d *Desktop) MarkRendererReady() {
	d.mu.Lock()
	d.rendererReady = true
	d.mu.Unlock()
}

// TakePendingPdf hands the queued PDF to the page once and clears it.
func (d *Desktop) TakePendingPdf() *DesktopPdfPayload {
	d.mu.Lock()
	defer d.mu.Unlock()
	payload := d.pending
	d.pending = nil
	return payload
}

// SetTitleBarTheme keeps the Windows caption buttons in sync with the theme.
func (d *Desktop) SetTitleBarTheme(ctx context.Context, dark bool) {
	win := mygo.CallerWindow(ctx)
	if win == nil {
		d.mu.Lock()
		win = d.mainWindow
		d.mu.Unlock()
	}
	if win == nil {
		return
	}
	if dark {
		win.SetWindowButtonsTheme(mygo.ThemeDark)
	} else {
		win.SetWindowButtonsTheme(mygo.ThemeLight)
	}
}

// OpenDataFolder reveals the app data folder in Explorer.
func (d *Desktop) OpenDataFolder() error {
	dir, err := userDataDir()
	if err != nil {
		return err
	}
	return mygo.Shell.OpenPath(dir)
}

// OpenCompareWindow opens a second window for side-by-side reading.
func (d *Desktop) OpenCompareWindow(hash, name string) error {
	hash = trimRunes(strings.TrimSpace(hash), 128)
	if hash == "" {
		return errors.New("缺少要对比的文档标识。")
	}
	name = trimRunes(name, 512)
	query := url.Values{}
	query.Set("compare", hash)
	if name != "" {
		query.Set("compareName", name)
	}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:           compareTitle,
		Width:           1180,
		Height:          900,
		MinWidth:        900,
		MinHeight:       640,
		TitleBarStyle:   mygo.TitleBarHidden,
		TitleBarHeight:  titleBarHeightPx,
		BackgroundColor: paperBackground,
		AutoHideMenuBar: true,
		Hidden:          hiddenTestWindow(),
		StateKey:        "compare",
		URL:             "/?" + query.Encode(),
	})
	d.mu.Lock()
	if d.compareWindows == nil {
		d.compareWindows = map[*mygo.Window]struct{}{}
	}
	d.compareWindows[win] = struct{}{}
	d.mu.Unlock()
	win.OnClosed(func() {
		d.mu.Lock()
		delete(d.compareWindows, win)
		d.mu.Unlock()
	})
	return nil
}

// ---- Update check ----

var versionRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?$`)

type parsedVersion struct {
	numbers    [3]int
	prerelease []string
}

func parseReleaseVersion(value string) (parsedVersion, bool) {
	match := versionRe.FindStringSubmatch(strings.TrimSpace(value))
	if match == nil {
		return parsedVersion{}, false
	}
	out := parsedVersion{}
	for i := 0; i < 3; i++ {
		n, err := strconv.Atoi(match[i+1])
		if err != nil {
			return parsedVersion{}, false
		}
		out.numbers[i] = n
	}
	if match[4] != "" {
		out.prerelease = strings.Split(match[4], ".")
	}
	return out, true
}

func comparePrerelease(a, b []string) int {
	if len(a) == 0 && len(b) == 0 {
		return 0
	}
	if len(a) == 0 {
		return 1
	}
	if len(b) == 0 {
		return -1
	}
	count := len(a)
	if len(b) > count {
		count = len(b)
	}
	isNumeric := func(s string) bool {
		if s == "" {
			return false
		}
		for _, r := range s {
			if r < '0' || r > '9' {
				return false
			}
		}
		return true
	}
	for i := 0; i < count; i++ {
		if i >= len(a) {
			return -1
		}
		if i >= len(b) {
			return 1
		}
		if a[i] == b[i] {
			continue
		}
		aNum, bNum := isNumeric(a[i]), isNumeric(b[i])
		if aNum && bNum {
			an, _ := strconv.Atoi(a[i])
			bn, _ := strconv.Atoi(b[i])
			if an > bn {
				return 1
			}
			return -1
		}
		if aNum {
			return -1
		}
		if bNum {
			return 1
		}
		if a[i] > b[i] {
			return 1
		}
		return -1
	}
	return 0
}

func isNewerRelease(current, latest string) bool {
	a, okA := parseReleaseVersion(current)
	b, okB := parseReleaseVersion(latest)
	if !okA || !okB {
		return false
	}
	for i := 0; i < 3; i++ {
		if b.numbers[i] != a.numbers[i] {
			return b.numbers[i] > a.numbers[i]
		}
	}
	return comparePrerelease(b.prerelease, a.prerelease) > 0
}

func releasesAPIURL() string {
	if override := strings.TrimSpace(os.Getenv("WENSHU_RELEASES_API_URL")); override != "" {
		return override
	}
	return releasesAPI
}

// CheckForUpdates asks GitHub for the latest release and compares versions.
func (d *Desktop) CheckForUpdates() (UpdateInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesAPIURL(), nil)
	if err != nil {
		return UpdateInfo{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "wenshu")
	resp, err := defaultHTTPClient.Do(req)
	if err != nil {
		return UpdateInfo{}, errors.New("无法连接 GitHub，请检查网络后重试。")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 403 || resp.StatusCode == 429 {
		return UpdateInfo{}, errors.New("GitHub API 请求过于频繁，请稍后重试。")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return UpdateInfo{}, fmt.Errorf("无法连接 GitHub（HTTP %d），请稍后重试。", resp.StatusCode)
	}
	var data struct {
		TagName     string `json:"tag_name"`
		HTMLURL     string `json:"html_url"`
		Body        string `json:"body"`
		PublishedAt string `json:"published_at"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2*1024*1024)).Decode(&data); err != nil {
		return UpdateInfo{}, errors.New("无法解析 GitHub 发布信息，请稍后重试。")
	}
	latest := strings.TrimPrefix(strings.TrimSpace(data.TagName), "v")
	if _, ok := parseReleaseVersion(latest); !ok {
		return UpdateInfo{}, errors.New("最新的发布标签不是有效版本号，无法比较。")
	}
	current := strings.TrimPrefix(mygo.App.Version(), "v")
	if current == "" {
		current = appVersion
	}
	pageURL := data.HTMLURL
	if pageURL == "" {
		pageURL = releasesPage + "/tag/v" + latest
	}
	return UpdateInfo{
		Current:     current,
		Latest:      latest,
		HasUpdate:   isNewerRelease(current, latest),
		URL:         pageURL,
		Notes:       trimRunes(data.Body, 4000),
		PublishedAt: data.PublishedAt,
	}, nil
}

// ---- PDF file association ----

func (d *Desktop) associationSupported() bool {
	return runtime.GOOS == "windows" && !mygo.IsDev()
}

func (d *Desktop) exePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", errors.New("找不到当前应用的可执行文件")
	}
	return exe, nil
}

// PdfAssociationStatus reports how Wenshu is registered as a PDF handler.
func (d *Desktop) PdfAssociationStatus() (PdfAssociationStatus, error) {
	if !d.associationSupported() {
		return unsupportedPdfAssociation(), nil
	}
	exe, err := d.exePath()
	if err != nil {
		return PdfAssociationStatus{}, err
	}
	return pdfAssociationStatus(exe), nil
}

// RegisterPdfAssociation registers Wenshu as a PDF handler for the chosen scope.
func (d *Desktop) RegisterPdfAssociation(scope PdfAssociationScope) (PdfAssociationStatus, error) {
	if !d.associationSupported() {
		return PdfAssociationStatus{}, errors.New("只有 Windows 桌面版支持注册 PDF 打开方式。")
	}
	if scope == "" {
		scope = ScopeUser
	}
	exe, err := d.exePath()
	if err != nil {
		return PdfAssociationStatus{}, err
	}
	if scope == ScopeMachine {
		if err := runElevatedAssociation(exe, ScopeMachine, "register"); err != nil {
			return PdfAssociationStatus{}, err
		}
		if err := removeUserPdfRegistration(); err != nil {
			log.Printf("[assoc] %v", err)
		}
		return pdfAssociationStatus(exe), nil
	}
	if scope != ScopeUser {
		return PdfAssociationStatus{}, errors.New("未知的注册范围")
	}
	return registerPdfAssociation(exe, ScopeUser)
}

// RemovePdfAssociation removes the registration for the requested scope, or
// the currently active scope when scope is empty.
func (d *Desktop) RemovePdfAssociation(scope string) (PdfAssociationStatus, error) {
	if !d.associationSupported() {
		return PdfAssociationStatus{}, errors.New("只有 Windows 桌面版支持移除 PDF 打开方式。")
	}
	exe, err := d.exePath()
	if err != nil {
		return PdfAssociationStatus{}, err
	}
	status := pdfAssociationStatus(exe)
	if status.IsDefault {
		return status, errors.New("文疏当前是默认 PDF 应用，请先在 Windows 设置中改为其他应用，再移除关联。")
	}
	chosen := scope
	if chosen == "" {
		if status.Scope != nil {
			chosen = string(*status.Scope)
		} else {
			chosen = string(ScopeUser)
		}
	}
	if PdfAssociationScope(chosen) == ScopeMachine {
		if err := runElevatedAssociation(exe, ScopeMachine, "remove"); err != nil {
			return PdfAssociationStatus{}, err
		}
		if _, err := removePdfAssociation(exe, ScopeUser); err != nil {
			log.Printf("[assoc] %v", err)
		}
		return pdfAssociationStatus(exe), nil
	}
	return removePdfAssociation(exe, ScopeUser)
}

// OpenPdfAssociationSettings opens Windows' Default Apps page.
func (d *Desktop) OpenPdfAssociationSettings() (PdfAssociationStatus, error) {
	if !d.associationSupported() {
		return PdfAssociationStatus{}, errors.New("只有 Windows 桌面版支持打开默认应用设置。")
	}
	exe, err := d.exePath()
	if err != nil {
		return PdfAssociationStatus{}, err
	}
	status := pdfAssociationStatus(exe)
	parameter := "registeredAppUser"
	if status.Scope != nil && *status.Scope == ScopeMachine {
		parameter = "registeredAppMachine"
	}
	target := "ms-settings:defaultapps"
	if status.Registered {
		target += "?" + parameter + "=" + url.QueryEscape(status.AppName)
	}
	if err := mygo.Shell.OpenExternal(target); err != nil {
		if fallbackErr := mygo.Shell.OpenExternal("ms-settings:defaultapps"); fallbackErr != nil {
			return status, fallbackErr
		}
	}
	return status, nil
}
