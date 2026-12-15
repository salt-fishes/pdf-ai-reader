package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/netproxy"
)

const (
	defaultAIBaseURL = "https://api.deepseek.com"
	defaultAIModel   = "deepseek-flash"
)

var (
	modelNameRe = regexp.MustCompile(`^[a-zA-Z0-9._:/-]{1,96}$`)
)

// mockModels is the fixed catalogue shown while MOCK_AI=1.
var mockModels = []string{"deepseek-flash", "deepseek-v4.1-flash", "qwen-vl-max", "glm-4v-plus"}

// Budget mirrors the soft token budget advertised to the frontend.
type Budget struct {
	Input  int `json:"input"`
	Output int `json:"output"`
}

// PublicConfig is the provider configuration shown to the page. It never
// includes the full API key.
type PublicConfig struct {
	Mode          string   `json:"mode"`
	Model         string   `json:"model"`
	Models        []string `json:"models"`
	BaseURLHost   string   `json:"baseUrlHost"`
	BaseURL       string   `json:"baseUrl"`
	ModelAllow    []string `json:"modelAllow"`
	KeyHint       string   `json:"keyHint"`
	Mock          bool     `json:"mock"`
	Origin        string   `json:"origin"`
	HasKey        bool     `json:"hasKey"`
	HasProxy      bool     `json:"hasProxy"`
	ProxyHost     string   `json:"proxyHost"`
	Budget        Budget   `json:"budget"`
	ContextWindow int      `json:"contextWindow"`
}

// ProviderInput is a partial provider update from the settings page.
type ProviderInput struct {
	BaseURL    *string   `json:"baseUrl,omitempty"`
	Model      *string   `json:"model,omitempty"`
	ModelAllow *[]string `json:"modelAllow,omitempty"`
	APIKey     *string   `json:"apiKey,omitempty"`
	ClearKey   *bool     `json:"clearKey,omitempty"`
	Proxy      *string   `json:"proxy,omitempty"`
	ClearProxy *bool     `json:"clearProxy,omitempty"`
}

// SaveProviderResult is returned after the provider settings were persisted.
type SaveProviderResult struct {
	OK         bool         `json:"ok"`
	KeyCleared bool         `json:"keyCleared"`
	Config     PublicConfig `json:"config"`
}

type providerEnv struct {
	mock       bool
	baseURL    string
	apiKey     string
	model      string
	modelAllow []string
}

type providerFileRaw struct {
	BaseURL    *string   `json:"baseUrl"`
	Model      *string   `json:"model"`
	ModelAllow *[]string `json:"modelAllow"`
	Proxy      *string   `json:"proxy"`
	APIKey     *string   `json:"apiKey"`
}

type providerFileWrite struct {
	BaseURL    string   `json:"baseUrl"`
	Model      string   `json:"model"`
	ModelAllow []string `json:"modelAllow"`
	Proxy      string   `json:"proxy"`
	APIKey     *string  `json:"apiKey,omitempty"`
}

type providerSnapshot struct {
	baseURL    string
	apiKey     string
	model      string
	modelAllow []string
	proxy      string
	mock       bool
}

// Provider stores the model service configuration and exposes the settings
// bindings. Its methods are callable from the frontend.
type Provider struct {
	mu             sync.Mutex
	dir            string
	loaded         bool
	env            providerEnv
	baseURL        string
	apiKey         string
	model          string
	modelAllow     []string
	proxy          string
	apiKeyFromFile bool
	clients        map[string]*http.Client
}

func readProviderEnv() providerEnv {
	env := providerEnv{
		mock:    os.Getenv("MOCK_AI") == "1",
		baseURL: normalizeBaseURL(os.Getenv("AI_BASE_URL")),
		apiKey:  os.Getenv("AI_API_KEY"),
		model:   strings.TrimSpace(os.Getenv("AI_MODEL")),
	}
	if env.baseURL == "" {
		env.baseURL = defaultAIBaseURL
	}
	if env.model == "" {
		env.model = defaultAIModel
	}
	env.modelAllow = normalizeAllow(strings.Split(os.Getenv("AI_MODEL_ALLOW"), ","))
	return env
}

func (p *Provider) setDir(dir string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.dir = dir
	p.ensureLoadedLocked()
}

func (p *Provider) ensureLoaded() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLoadedLocked()
}

func (p *Provider) ensureLoadedLocked() {
	if p.loaded {
		return
	}
	p.loaded = true
	p.env = readProviderEnv()
	if p.clients == nil {
		p.clients = map[string]*http.Client{}
	}
	raw := providerFileRaw{}
	if p.dir != "" {
		_, _ = readJSONFile(filepath.Join(p.dir, "provider.json"), &raw)
	}
	baseURL := p.env.baseURL
	model := p.env.model
	apiKey := p.env.apiKey
	modelAllow := p.env.modelAllow
	proxy := ""
	apiKeyFromFile := false
	if raw.BaseURL != nil {
		baseURL = normalizeBaseURL(*raw.BaseURL)
	}
	if raw.Model != nil {
		model = strings.TrimSpace(*raw.Model)
	}
	if raw.APIKey != nil {
		apiKey = *raw.APIKey
		apiKeyFromFile = true
	}
	if raw.ModelAllow != nil {
		modelAllow = normalizeAllow(*raw.ModelAllow)
	}
	if raw.Proxy != nil {
		if normalized, ok := normalizeProxyURL(*raw.Proxy); ok {
			proxy = normalized
		} else {
			proxy = ""
		}
	}
	if model == "" {
		model = defaultAIModel
	}
	if baseURL == "" {
		baseURL = defaultAIBaseURL
	}
	if modelAllow == nil {
		modelAllow = []string{}
	}
	p.baseURL = baseURL
	p.model = model
	p.apiKey = apiKey
	p.modelAllow = modelAllow
	p.proxy = proxy
	p.apiKeyFromFile = apiKeyFromFile
}

func (p *Provider) snapshot() providerSnapshot {
	p.ensureLoaded()
	p.mu.Lock()
	defer p.mu.Unlock()
	return providerSnapshot{
		baseURL:    p.baseURL,
		apiKey:     p.apiKey,
		model:      p.model,
		modelAllow: append([]string(nil), p.modelAllow...),
		proxy:      p.proxy,
		mock:       p.env.mock,
	}
}

// httpClient returns a client for the saved proxy, or the system proxy when
// none is saved. The empty string key covers the system/default client.
func (p *Provider) httpClient() *http.Client {
	s := p.snapshot()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.clients == nil {
		p.clients = map[string]*http.Client{}
	}
	if client, ok := p.clients[s.proxy]; ok {
		return client
	}
	transport := netproxy.Transport()
	if s.proxy != "" {
		transport = transport.Clone()
		if u, err := url.Parse(s.proxy); err == nil {
			transport.Proxy = http.ProxyURL(u)
		}
	}
	client := &http.Client{Transport: transport}
	p.clients[s.proxy] = client
	return client
}

func normalizeBaseURL(value string) string {
	return strings.TrimRight(strings.TrimSpace(value), "/")
}

func normalizeAllow(list []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, item := range list {
		value := strings.TrimSpace(item)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

// normalizeProxyURL accepts only HTTP(S) proxy URLs. Credentials, if present,
// stay in the URL.
func normalizeProxyURL(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", false
	}
	u.Scheme = scheme
	// Match the URL serialization the old Node code used: host names are
	// lower case and default ports are omitted.
	hostname := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if strings.Contains(hostname, ":") {
		hostname = "[" + hostname + "]"
	}
	if port != "" {
		u.Host = hostname + ":" + port
	} else {
		u.Host = hostname
	}
	return strings.TrimRight(u.String(), "/"), true
}

func hostOf(value string) string {
	u, err := url.Parse(value)
	if err != nil {
		return ""
	}
	return u.Host
}

func apiErrorText(message, hint string) string {
	if hint != "" {
		return fmt.Sprintf("%s（%s）", message, hint)
	}
	return message
}

func (p *Provider) publicConfigLocked() PublicConfig {
	models := []string{}
	if p.env.mock {
		models = append(models, mockModels...)
	} else if len(p.modelAllow) > 0 {
		models = append(models, p.modelAllow...)
	} else {
		models = append(models, p.model)
	}
	host := hostOf(p.baseURL)
	if host == "" {
		host = p.baseURL
	}
	keyHint := ""
	if p.apiKey != "" {
		keyHint = lastRunes(p.apiKey, 4)
	}
	allow := append([]string{}, p.modelAllow...)
	return PublicConfig{
		Mode:          "server",
		Model:         p.model,
		Models:        models,
		BaseURLHost:   host,
		BaseURL:       p.baseURL,
		ModelAllow:    allow,
		KeyHint:       keyHint,
		Mock:          p.env.mock,
		Origin:        "",
		HasKey:        p.apiKey != "",
		HasProxy:      p.proxy != "",
		ProxyHost:     hostOf(p.proxy),
		Budget:        Budget{Input: 1_000_000, Output: 8_000},
		ContextWindow: 1_000_000,
	}
}

// Config returns the public provider configuration.
func (p *Provider) Config() (PublicConfig, error) {
	p.ensureLoaded()
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.publicConfigLocked(), nil
}

// Models lists the models the configured provider accepts. In mock mode it
// returns the fixed demo catalogue.
func (p *Provider) Models() ([]string, error) {
	s := p.snapshot()
	if s.mock {
		return append([]string{}, mockModels...), nil
	}
	if s.apiKey == "" {
		return nil, errors.New("服务端未配置 AI_API_KEY")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/models", nil)
	if err != nil {
		return nil, fmt.Errorf("无法连接模型服务（%v）", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return nil, errors.New("无法连接模型服务")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
		return nil, fmt.Errorf("上游返回 %d", resp.StatusCode)
	}
	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, errors.New("无法连接模型服务")
	}
	discovered := []string{}
	for _, item := range payload.Data {
		if item.ID != "" {
			discovered = append(discovered, item.ID)
		}
	}
	models := []string{}
	if len(s.modelAllow) > 0 {
		allowed := map[string]bool{}
		for _, id := range s.modelAllow {
			allowed[id] = true
		}
		for _, id := range discovered {
			if allowed[id] {
				models = append(models, id)
			}
		}
	} else {
		models = discovered
	}
	if len(models) > 0 {
		return models, nil
	}
	if len(s.modelAllow) > 0 {
		return append([]string{}, s.modelAllow...), nil
	}
	return []string{s.model}, nil
}

// Save validates and persists a provider change. It returns an error suitable
// for the settings page when validation or saving fails.
func (p *Provider) Save(input ProviderInput) (SaveProviderResult, error) {
	s := p.snapshot()
	p.mu.Lock()
	defer p.mu.Unlock()

	baseURL := s.baseURL
	if input.BaseURL != nil {
		baseURL = normalizeBaseURL(*input.BaseURL)
	}
	oldHost := hostOf(s.baseURL)
	newHost := hostOf(baseURL)
	hostChanged := oldHost != "" && newHost != "" && oldHost != newHost
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return SaveProviderResult{}, errors.New("Base URL 必须是 http(s) 地址")
	}

	model := s.model
	if input.Model != nil && strings.TrimSpace(*input.Model) != "" {
		model = strings.TrimSpace(*input.Model)
	}
	if !modelNameRe.MatchString(model) {
		return SaveProviderResult{}, errors.New("模型名不合法")
	}
	allowInput := s.modelAllow
	if input.ModelAllow != nil {
		allowInput = *input.ModelAllow
	}
	modelAllow := normalizeAllow(allowInput)
	for _, item := range modelAllow {
		if !modelNameRe.MatchString(item) {
			return SaveProviderResult{}, fmt.Errorf("允许列表中的模型名不合法：%s", item)
		}
	}

	runtimeProxy := p.proxy
	savedProxy := p.proxy
	providedProxy := ""
	if input.Proxy != nil {
		providedProxy = strings.TrimSpace(*input.Proxy)
	}
	if input.ClearProxy != nil && *input.ClearProxy {
		runtimeProxy = ""
		savedProxy = ""
	} else if providedProxy != "" {
		normalized, ok := normalizeProxyURL(providedProxy)
		if !ok {
			return SaveProviderResult{}, errors.New(apiErrorText("代理地址不合法", "请使用 http:// 或 https:// 地址"))
		}
		runtimeProxy = normalized
		savedProxy = normalized
	}

	runtimeKey := p.apiKey
	var savedKey *string
	if p.apiKeyFromFile {
		value := p.apiKey
		savedKey = &value
	}
	keyCleared := false
	if input.ClearKey != nil && *input.ClearKey {
		empty := ""
		runtimeKey = ""
		savedKey = &empty
		keyCleared = true
	}
	providedKey := ""
	if input.APIKey != nil {
		providedKey = strings.TrimSpace(*input.APIKey)
	}
	if providedKey != "" {
		if len([]rune(providedKey)) > 512 {
			return SaveProviderResult{}, errors.New("API Key 过长")
		}
		runtimeKey = providedKey
		savedKey = &providedKey
	} else if hostChanged && !(input.ClearKey != nil && *input.ClearKey) {
		empty := ""
		runtimeKey = ""
		savedKey = &empty
		keyCleared = true
	}

	file := providerFileWrite{
		BaseURL:    baseURL,
		Model:      model,
		ModelAllow: modelAllow,
		Proxy:      savedProxy,
		APIKey:     savedKey,
	}
	if p.dir != "" {
		if err := writeJSONFile(filepath.Join(p.dir, "provider.json"), file, 0o600); err != nil {
			return SaveProviderResult{}, errors.New(apiErrorText("无法保存模型服务配置", err.Error()))
		}
	}
	p.apiKeyFromFile = savedKey != nil
	p.baseURL = baseURL
	p.apiKey = runtimeKey
	p.model = model
	p.modelAllow = modelAllow
	p.proxy = runtimeProxy
	return SaveProviderResult{OK: true, KeyCleared: keyCleared, Config: p.publicConfigLocked()}, nil
}

func lastRunes(value string, n int) string {
	runes := []rune(value)
	if len(runes) <= n {
		return value
	}
	return string(runes[len(runes)-n:])
}
