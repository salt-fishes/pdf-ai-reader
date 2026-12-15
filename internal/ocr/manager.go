package ocr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Config wires the OCR manager into the application. The optional override
// fields exist for tests; production callers only set the first four.
type Config struct {
	DataDir         string
	AppVersion      string
	Bundled         fs.FS
	Transport       http.RoundTripper
	ModelsDir       string
	RuntimeDir      string
	TinyBaseURL     string
	PackVersion     string
	PackURL         string
	PackChecksumURL string
}

type downloadState struct {
	active     bool
	downloaded int64
	total      int64
	error      *string
}

type job struct {
	id       int64
	priority int
	ctx      context.Context
	image    []byte
	done     chan jobOutcome
}

type jobOutcome struct {
	result Result
	err    error
}

// Manager owns the OCR model/runtime download states, the recognition queue
// and the ONNX Runtime sessions.
type Manager struct {
	cfg Config

	specs      map[ModelID]*modelSpec
	tinyBase   string
	modelsRoot string

	client           *http.Client
	noRedirectClient *http.Client

	customSource *string

	preferredRoot       string
	fallbackRoot        string
	packVersion         string
	packURL             string
	packURLs            []string
	packURLFromEnv      bool
	checksumURL         string
	downloadedAssetName string

	mu                sync.Mutex
	cond              *sync.Cond
	closed            bool
	activeModel       ModelID
	downloads         map[ModelID]*downloadState
	installingModels  map[ModelID]bool
	runtimeState      runtimeState
	runtimeInstalling bool
	runtimeDone       chan struct{}
	runtimeLastErr    error
	workerError       *string

	queue      []*job
	seq        int64
	runningJob *job

	// workerMu serializes use and replacement of the engine sessions.
	workerMu    sync.Mutex
	engine      *Engine
	engineModel ModelID
}

// NewManager builds the OCR service and starts its single worker goroutine.
func NewManager(cfg Config) *Manager {
	m := &Manager{cfg: cfg}
	m.cond = sync.NewCond(&m.mu)

	tinyBase := strings.TrimSpace(cfg.TinyBaseURL)
	if tinyBase == "" {
		tinyBase = strings.TrimSpace(os.Getenv("OCR_MODEL_BASE_URL"))
	}
	if tinyBase == "" {
		tinyBase = oarDefaultBase
	}
	m.tinyBase = strings.TrimRight(tinyBase, "/")
	m.specs = buildModels(m.tinyBase)

	modelsRoot := strings.TrimSpace(cfg.ModelsDir)
	if modelsRoot == "" {
		if env := strings.TrimSpace(os.Getenv("OCR_MODEL_DIR")); env != "" {
			if abs, err := filepath.Abs(env); err == nil {
				modelsRoot = abs
			} else {
				modelsRoot = env
			}
		} else if cfg.DataDir != "" {
			modelsRoot = filepath.Join(cfg.DataDir, "ocr-models")
		} else {
			modelsRoot = filepath.Join(os.TempDir(), "wenshu-ocr-data", "ocr-models")
		}
	}
	m.modelsRoot = modelsRoot

	runtimeRoot := strings.TrimSpace(cfg.RuntimeDir)
	if runtimeRoot == "" {
		if env := strings.TrimSpace(os.Getenv("OCR_RUNTIME_DIR")); env != "" {
			if abs, err := filepath.Abs(env); err == nil {
				runtimeRoot = abs
			} else {
				runtimeRoot = env
			}
		} else if cfg.DataDir != "" {
			runtimeRoot = filepath.Join(cfg.DataDir, "ocr-runtime")
		} else {
			runtimeRoot = filepath.Join(os.TempDir(), "wenshu-ocr-data", "ocr-runtime")
		}
	}
	m.preferredRoot = runtimeRoot
	m.fallbackRoot = filepath.Join(os.TempDir(), "wenshu-ocr", fmt.Sprintf("runtime-v%d", runtimeFormat))

	packVersion := strings.TrimSpace(cfg.PackVersion)
	if packVersion == "" {
		packVersion = strings.TrimSpace(os.Getenv("OCR_PACK_VERSION"))
	}
	if packVersion == "" {
		packVersion = strings.TrimSpace(cfg.AppVersion)
	}
	packVersion = strings.TrimPrefix(packVersion, "v")
	m.packVersion = packVersion

	customPackURL := strings.TrimSpace(cfg.PackURL)
	if customPackURL == "" {
		customPackURL = strings.TrimSpace(os.Getenv("OCR_PACK_URL"))
	}
	if customPackURL != "" {
		m.packURLFromEnv = true
		m.packURL = customPackURL
		m.packURLs = []string{customPackURL}
	} else if packVersion != "" {
		m.packURLs = make([]string, 0, 2)
		for _, name := range m.runtimeAssetNames() {
			m.packURLs = append(m.packURLs, fmt.Sprintf("%s/v%s/%s", releaseRoot, packVersion, name))
		}
		if len(m.packURLs) > 0 {
			m.packURL = m.packURLs[0]
		}
	}
	checksumURL := strings.TrimSpace(cfg.PackChecksumURL)
	if checksumURL == "" {
		checksumURL = strings.TrimSpace(os.Getenv("OCR_PACK_SHA_URL"))
	}
	if checksumURL == "" && packVersion != "" {
		checksumURL = fmt.Sprintf("%s/v%s/SHA256SUMS.txt", releaseRoot, packVersion)
	}
	m.checksumURL = checksumURL

	transport := cfg.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	m.client = &http.Client{Transport: transport}
	m.noRedirectClient = &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	m.downloads = make(map[ModelID]*downloadState, len(modelOrder))
	for _, id := range modelOrder {
		m.downloads[id] = &downloadState{total: m.modelBytes(id)}
	}
	m.installingModels = make(map[ModelID]bool)
	m.activeModel = ModelTiny
	if env := strings.TrimSpace(os.Getenv("OCR_MODEL")); isValidModelID(ModelID(env)) {
		m.activeModel = ModelID(env)
	}
	m.customSource = m.loadCustomSource()
	m.cleanupRuntimeLeftovers()
	go m.workerLoop()
	return m
}

func (m *Manager) modelDownloadStateLocked(id ModelID) downloadState {
	if st := m.downloads[id]; st != nil {
		return *st
	}
	return downloadState{total: m.modelBytes(id)}
}

// Status returns the combined OCR state.
func (m *Manager) Status() StatusInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.statusLocked()
}

func (m *Manager) statusLocked() StatusInfo {
	active := m.activeModel
	spec := m.specs[active]
	download := m.modelDownloadStateLocked(active)
	installed := m.modelsInstalled(active)
	runtimeInfo := m.runtimeInfoLocked()
	runtimePhase := runtimeInfo.Downloading
	modelPhase := !runtimePhase && download.active
	total := m.modelBytes(active)
	downloaded := total
	if !installed {
		downloaded = m.installedBytes(active)
	}
	available := make([]ModelInfo, 0, len(modelOrder))
	installedModels := make([]ModelID, 0, len(modelOrder))
	for _, id := range modelOrder {
		s := m.specs[id]
		state := m.modelDownloadStateLocked(id)
		isInstalled := m.modelsInstalled(id)
		if isInstalled {
			installedModels = append(installedModels, id)
		}
		modelTotal := m.modelBytes(id)
		var bytes int64
		if isInstalled {
			bytes = modelTotal
		} else {
			bytes = m.installedBytes(id)
		}
		progress := 0.0
		if modelTotal > 0 {
			progress = math.Min(1, float64(bytes)/float64(modelTotal))
		}
		available = append(available, ModelInfo{
			ID:          id,
			Label:       s.Label,
			Speed:       s.Speed,
			Note:        s.Note,
			ApproxBytes: s.ApproxBytes,
			Installed:   isInstalled,
			Downloading: state.active,
			Progress:    progress,
		})
	}
	var errMsg *string
	if runtimeInfo.Error != nil {
		errMsg = runtimeInfo.Error
	} else if download.error != nil {
		errMsg = download.error
	} else if m.workerError != nil {
		errMsg = m.workerError
	}
	var phase *string
	if runtimePhase {
		p := "runtime"
		phase = &p
	} else if modelPhase {
		p := "model"
		phase = &p
	}
	status := StatusInfo{
		Installed:       installed,
		Ready:           m.engine != nil && m.engineModel == active,
		Downloading:     runtimePhase || modelPhase,
		Model:           spec.Label,
		ActiveModel:     active,
		AvailableModels: available,
		InstalledModels: installedModels,
		Error:           errMsg,
		Dir:             m.modelDirDisplay(active),
		Busy:            m.runningJob != nil,
		Queued:          len(m.queue),
		Runtime:         runtimeInfo,
		Phase:           phase,
	}
	if runtimePhase {
		status.Downloaded = runtimeInfo.Downloaded
		status.Total = runtimeInfo.Total
		status.Progress = runtimeInfo.Progress
	} else if modelPhase {
		status.Downloaded = download.downloaded
		status.Total = download.total
		if download.total > 0 {
			status.Progress = math.Min(1, float64(download.downloaded)/float64(download.total))
		}
	} else {
		status.Downloaded = downloaded
		status.Total = total
		if installed {
			status.Progress = 1
		} else if total > 0 {
			status.Progress = math.Min(1, float64(downloaded)/float64(total))
		}
	}
	return status
}

// Install starts downloading the runtime pack and model in the background.
func (m *Manager) Install(id ModelID) error {
	if !isValidModelID(id) {
		return errors.New("未知的 OCR 模型")
	}
	m.mu.Lock()
	if m.installingModels[id] {
		m.mu.Unlock()
		return nil
	}
	installed := m.modelsInstalled(id)
	runtimeInstalled := m.resolveRuntimeRoot() != ""
	if installed && runtimeInstalled {
		m.mu.Unlock()
		return nil
	}
	m.installingModels[id] = true
	m.mu.Unlock()
	go func() {
		defer func() {
			m.mu.Lock()
			delete(m.installingModels, id)
			m.mu.Unlock()
		}()
		if err := m.ensureRuntime(false); err != nil {
			return
		}
		_ = m.installModel(id)
	}()
	return nil
}

// Repair stops the worker and re-downloads the runtime pack in the background.
func (m *Manager) Repair() error {
	_, _ = m.beginInstallRuntime(true)
	return nil
}

// SetModel switches the active OCR model and releases the old sessions.
func (m *Manager) SetModel(id ModelID) (StatusInfo, error) {
	if !isValidModelID(id) {
		return StatusInfo{}, errors.New("未知的 OCR 模型")
	}
	m.mu.Lock()
	changed := m.activeModel != id
	if changed {
		m.activeModel = id
		for _, job := range m.queue {
			job.done <- jobOutcome{err: errors.New("OCR 模型已切换")}
		}
		m.queue = nil
	}
	m.mu.Unlock()
	if changed {
		m.workerMu.Lock()
		m.mu.Lock()
		eng := m.engine
		m.engine = nil
		m.engineModel = ""
		m.workerError = nil
		m.mu.Unlock()
		if eng != nil {
			_ = eng.Close()
		}
		m.workerMu.Unlock()
	}
	return m.Status(), nil
}

// Recognize queues one image for recognition, honoring priority and context
// cancellation while the job waits in the queue.
func (m *Manager) Recognize(ctx context.Context, image []byte, mime string, priority Priority) (Result, error) {
	if len(image) < 64 {
		return Result{}, errors.New("图片数据为空")
	}
	if len(image) > 8*1024*1024 {
		return Result{}, errors.New("图片超过 8MB")
	}
	m.mu.Lock()
	runtimeOK := m.resolveRuntimeRoot() != ""
	if !runtimeOK {
		m.mu.Unlock()
		return Result{}, errors.New("OCR 组件尚未下载")
	}
	active := m.activeModel
	if !m.modelsInstalled(active) {
		m.mu.Unlock()
		return Result{}, errors.New("OCR 模型尚未下载")
	}
	if ctx.Err() != nil {
		m.mu.Unlock()
		return Result{}, errors.New("OCR 请求已取消")
	}
	m.seq++
	j := &job{
		id:       m.seq,
		priority: priorityValue(priority),
		ctx:      ctx,
		image:    image,
		done:     make(chan jobOutcome, 1),
	}
	m.queue = append(m.queue, j)
	m.cond.Signal()
	m.mu.Unlock()

	select {
	case out := <-j.done:
		return out.result, out.err
	case <-ctx.Done():
		m.mu.Lock()
		for i, q := range m.queue {
			if q == j {
				m.queue = append(m.queue[:i], m.queue[i+1:]...)
				break
			}
		}
		m.mu.Unlock()
		return Result{}, errors.New("OCR 请求已取消")
	}
}

func priorityValue(priority Priority) int {
	switch priority {
	case PriorityHigh:
		return 0
	case PriorityLow:
		return 2
	default:
		return 1
	}
}

func (m *Manager) workerLoop() {
	for {
		m.mu.Lock()
		for len(m.queue) == 0 && !m.closed {
			m.cond.Wait()
		}
		if m.closed {
			m.mu.Unlock()
			return
		}
		sort.SliceStable(m.queue, func(i, j int) bool {
			if m.queue[i].priority != m.queue[j].priority {
				return m.queue[i].priority < m.queue[j].priority
			}
			return m.queue[i].id < m.queue[j].id
		})
		j := m.queue[0]
		m.queue = m.queue[1:]
		m.runningJob = j
		m.mu.Unlock()

		m.workerMu.Lock()
		outcome := m.runJob(j)
		m.workerMu.Unlock()

		m.mu.Lock()
		if m.runningJob == j {
			m.runningJob = nil
		}
		m.mu.Unlock()
		j.done <- outcome
	}
}

func (m *Manager) runJob(j *job) jobOutcome {
	if j.ctx != nil && j.ctx.Err() != nil {
		return jobOutcome{err: errors.New("OCR 请求已取消")}
	}
	started := time.Now()
	m.mu.Lock()
	model := m.activeModel
	m.mu.Unlock()
	eng, err := m.ensureEngine(model)
	if err != nil {
		return jobOutcome{err: err}
	}
	result, err := eng.Recognize(j.image, started)
	if err != nil {
		return jobOutcome{err: err}
	}
	return jobOutcome{result: result}
}

func (m *Manager) setWorkerError(msg string) {
	m.mu.Lock()
	m.workerError = &msg
	m.mu.Unlock()
}

func (m *Manager) ensureEngine(model ModelID) (*Engine, error) {
	for {
		m.mu.Lock()
		if m.engine != nil && m.engineModel == model {
			eng := m.engine
			m.mu.Unlock()
			return eng, nil
		}
		current := m.activeModel
		closed := m.closed
		m.mu.Unlock()
		if closed {
			return nil, errors.New("OCR 服务已关闭")
		}
		if current != model {
			model = current
			continue
		}
		root := m.resolveRuntimeRoot()
		if root == "" {
			err := errors.New("OCR 组件尚未下载")
			m.setWorkerError(err.Error())
			return nil, err
		}
		if !m.modelsInstalled(model) {
			err := errors.New("OCR 模型尚未下载")
			m.setWorkerError(err.Error())
			return nil, err
		}
		files, err := m.engineModelFiles(model)
		if err != nil {
			m.setWorkerError(err.Error())
			return nil, err
		}
		eng, err := Open(filepath.Join(root, "onnxruntime.dll"), files)
		if err != nil {
			m.setWorkerError(err.Error())
			return nil, err
		}
		m.mu.Lock()
		if m.closed {
			m.mu.Unlock()
			_ = eng.Close()
			return nil, errors.New("OCR 服务已关闭")
		}
		if m.activeModel != model {
			next := m.activeModel
			m.mu.Unlock()
			_ = eng.Close()
			model = next
			continue
		}
		m.engine = eng
		m.engineModel = model
		m.workerError = nil
		m.mu.Unlock()
		return eng, nil
	}
}

func (m *Manager) engineModelFiles(model ModelID) (ModelFiles, error) {
	spec := m.specs[model]
	if model == ModelTiny {
		if m.modelsRoot != "" {
			for _, dir := range []string{m.modelsRoot, filepath.Join(m.modelsRoot, spec.Dir)} {
				if _, _, ok := m.installedFilesAt(dir, spec); ok {
					return ModelFiles{
						DetPath:  filepath.Join(dir, spec.Files[0].Name),
						RecPath:  filepath.Join(dir, spec.Files[1].Name),
						DictPath: filepath.Join(dir, spec.Files[2].Name),
					}, nil
				}
			}
		}
		if m.cfg.Bundled != nil {
			det, err := fs.ReadFile(m.cfg.Bundled, path.Join(spec.Dir, spec.Files[0].Name))
			if err != nil {
				return ModelFiles{}, errors.New("OCR 模型尚未下载")
			}
			rec, err := fs.ReadFile(m.cfg.Bundled, path.Join(spec.Dir, spec.Files[1].Name))
			if err != nil {
				return ModelFiles{}, errors.New("OCR 模型尚未下载")
			}
			dict, err := fs.ReadFile(m.cfg.Bundled, path.Join(spec.Dir, spec.Files[2].Name))
			if err != nil {
				return ModelFiles{}, errors.New("OCR 模型尚未下载")
			}
			return ModelFiles{DetBytes: det, RecBytes: rec, DictBytes: dict}, nil
		}
		return ModelFiles{}, errors.New("OCR 模型尚未下载")
	}
	dir := m.modelWritableDir(model)
	return ModelFiles{
		DetPath:  filepath.Join(dir, spec.Files[0].Name),
		RecPath:  filepath.Join(dir, spec.Files[1].Name),
		DictPath: filepath.Join(dir, spec.Files[2].Name),
	}, nil
}

func (m *Manager) installModel(id ModelID) error {
	if m.modelsInstalled(id) {
		return nil
	}
	spec := m.specs[id]
	modelTotal := m.modelBytes(id)
	m.mu.Lock()
	st := m.downloads[id]
	st.active = true
	st.downloaded = 0
	st.error = nil
	st.total = modelTotal
	m.mu.Unlock()
	base := int64(0)
	for _, file := range spec.Files {
		if err := m.downloadModelFile(id, file, base, modelTotal); err != nil {
			msg := err.Error()
			m.mu.Lock()
			st.active = false
			st.error = &msg
			m.mu.Unlock()
			return err
		}
		base += file.Bytes
	}
	m.mu.Lock()
	st.active = false
	st.downloaded = st.total
	m.mu.Unlock()
	return nil
}

func (m *Manager) modelFileURL(id ModelID, file fileSpec) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.modelFileURLLocked(id, file)
}

func remoteHost(rawURL string) string {
	if parsed, err := http.NewRequest(http.MethodGet, rawURL, nil); err == nil && parsed.URL.Host != "" {
		return parsed.URL.Host
	}
	return rawURL
}

func (m *Manager) downloadModelFile(id ModelID, file fileSpec, baseBytes, baseTotal int64) error {
	dir := m.modelWritableDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("无法创建模型目录：%w", err)
	}
	target := filepath.Join(dir, file.Name)
	size := fileSize(target)
	if fileComplete(file, size) {
		downloaded := baseBytes + minInt64(file.Bytes, size)
		m.mu.Lock()
		if st := m.downloads[id]; st != nil {
			st.downloaded = downloaded
		}
		m.mu.Unlock()
		return nil
	}
	part := target + ".part"
	_ = os.Remove(part)
	rawURL := m.modelFileURL(id, file)
	host := remoteHost(rawURL)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return fmt.Errorf("无法连接模型下载源（%s）", host)
	}
	headerTimer := time.AfterFunc(30*time.Second, cancel)
	resp, err := m.client.Do(req)
	headerTimer.Stop()
	if err != nil {
		return fmt.Errorf("无法连接模型下载源（%s）", host)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("模型下载失败（%d）", resp.StatusCode)
	}
	if htmlContentTypeRe.MatchString(resp.Header.Get("Content-Type")) {
		return errors.New("下载源返回了网页而不是模型文件")
	}
	contentLength := resp.ContentLength
	if contentLength > maxModelBytes {
		return errors.New("模型文件超过 64MB 上限")
	}
	expected := file.Bytes
	if contentLength > 0 {
		expected = contentLength
	}
	total := baseTotal
	if baseBytes+expected > total {
		total = baseBytes + expected
	}
	m.mu.Lock()
	if st := m.downloads[id]; st != nil {
		st.total = total
	}
	m.mu.Unlock()

	out, err := os.Create(part)
	if err != nil {
		return err
	}
	buf := make([]byte, 64*1024)
	var received int64
	var copyErr error
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := out.Write(buf[:n]); err != nil {
				copyErr = err
				break
			}
			received += int64(n)
			downloaded := baseBytes + received
			if downloaded > total {
				downloaded = total
			}
			m.mu.Lock()
			if st := m.downloads[id]; st != nil {
				st.downloaded = downloaded
			}
			m.mu.Unlock()
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			copyErr = readErr
			break
		}
	}
	if closeErr := out.Close(); closeErr != nil && copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		_ = os.Remove(part)
		return copyErr
	}
	written := fileSize(part)
	if !fileComplete(file, written) {
		_ = os.Remove(part)
		return fmt.Errorf("模型文件不完整：%s", file.Name)
	}
	if err := os.Rename(part, target); err != nil {
		_ = os.Remove(part)
		return err
	}
	downloaded := baseBytes + written
	if downloaded > total {
		downloaded = total
	}
	m.mu.Lock()
	if st := m.downloads[id]; st != nil {
		st.downloaded = downloaded
	}
	m.mu.Unlock()
	return nil
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func (m *Manager) shutdownWorker() {
	m.workerMu.Lock()
	defer m.workerMu.Unlock()
	m.mu.Lock()
	for _, j := range m.queue {
		j.done <- jobOutcome{err: errors.New("OCR 服务已关闭")}
	}
	m.queue = nil
	eng := m.engine
	m.engine = nil
	m.engineModel = ""
	m.cond.Broadcast()
	m.mu.Unlock()
	if eng != nil {
		_ = eng.Close()
	}
}

// Close stops the worker and releases sessions; it is used by tests and app
// shutdown.
func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	for _, j := range m.queue {
		j.done <- jobOutcome{err: errors.New("OCR 服务已关闭")}
	}
	m.queue = nil
	m.cond.Broadcast()
	m.mu.Unlock()

	m.workerMu.Lock()
	m.mu.Lock()
	eng := m.engine
	m.engine = nil
	m.engineModel = ""
	m.mu.Unlock()
	if eng != nil {
		_ = eng.Close()
	}
	m.workerMu.Unlock()
}
