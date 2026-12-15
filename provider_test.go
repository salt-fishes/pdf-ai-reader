package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func boolPtr(v bool) *bool             { return &v }
func strPtr(v string) *string          { return &v }
func strSlicePtr(v []string) *[]string { return &v }

func TestNormalizeProxyURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"", "", false},
		{"  http://127.0.0.1:7890/ ", "http://127.0.0.1:7890", true},
		{"https://user:pass@proxy.example:443", "https://user:pass@proxy.example", true},
		{"socks5://127.0.0.1:1080", "", false},
		{"not a url", "", false},
	}
	for _, tc := range cases {
		got, ok := normalizeProxyURL(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("normalizeProxyURL(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestProviderConfigMockEnv(t *testing.T) {
	t.Setenv("MOCK_AI", "1")
	t.Setenv("AI_MODEL", "custom-model")
	t.Setenv("AI_MODEL_ALLOW", "custom-model, other-model ,custom-model")
	dir := t.TempDir()
	p := &Provider{}
	p.setDir(dir)
	cfg, err := p.Config()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Mock || cfg.Model != "custom-model" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if len(cfg.Models) != len(mockModels) || cfg.Models[0] != "deepseek-flash" {
		t.Fatalf("mock models = %v", cfg.Models)
	}
	if len(cfg.ModelAllow) != 2 || cfg.ModelAllow[0] != "custom-model" || cfg.ModelAllow[1] != "other-model" {
		t.Fatalf("model allow = %v", cfg.ModelAllow)
	}
	if cfg.ContextWindow != 1_000_000 || cfg.Budget.Input != 1_000_000 || cfg.Budget.Output != 8_000 {
		t.Fatalf("budget = %+v", cfg)
	}
}

func TestProviderSavePersistsAndClearsKeyOnHostChange(t *testing.T) {
	t.Setenv("MOCK_AI", "")
	t.Setenv("AI_BASE_URL", "https://api.example.com")
	t.Setenv("AI_API_KEY", "env-secret-key")
	t.Setenv("AI_MODEL", "deepseek-flash")
	t.Setenv("AI_MODEL_ALLOW", "")
	dir := t.TempDir()
	p := &Provider{}
	p.setDir(dir)

	cfg, _ := p.Config()
	if !cfg.HasKey || cfg.KeyHint != "-key" || cfg.BaseURLHost != "api.example.com" {
		t.Fatalf("unexpected initial config: %+v", cfg)
	}
	// Saving without a key keeps the environment key (not written to disk).
	allow := []string{"deepseek-flash", "deepseek-vl"}
	res, err := p.Save(ProviderInput{ModelAllow: strSlicePtr(allow)})
	if err != nil {
		t.Fatal(err)
	}
	if res.KeyCleared || len(res.Config.ModelAllow) != 2 {
		t.Fatalf("unexpected save result: %+v", res)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "provider.json"))
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if _, hasKey := stored["apiKey"]; hasKey {
		t.Fatalf("environment key must not be persisted: %s", raw)
	}

	// Supplying a key persists it and updates the hint.
	res, err = p.Save(ProviderInput{APIKey: strPtr("sk-new-123456")})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Config.HasKey || res.Config.KeyHint != "3456" {
		t.Fatalf("key not updated: %+v", res.Config)
	}
	// Changing the host without a new key clears the saved key.
	res, err = p.Save(ProviderInput{BaseURL: strPtr("https://other.example.com/v1/")})
	if err != nil {
		t.Fatal(err)
	}
	if !res.KeyCleared || res.Config.HasKey || res.Config.BaseURL != "https://other.example.com/v1" {
		t.Fatalf("host change must clear key: %+v", res)
	}

	// A fresh Provider reads the persisted file.
	reloaded := &Provider{}
	reloaded.setDir(dir)
	cfg2, _ := reloaded.Config()
	if cfg2.HasKey || cfg2.BaseURL != "https://other.example.com/v1" || cfg2.ModelAllow[1] != "deepseek-vl" {
		t.Fatalf("reloaded config = %+v", cfg2)
	}

	// Validation errors.
	if _, err := p.Save(ProviderInput{BaseURL: strPtr("ftp://x")}); err == nil || err.Error() != "Base URL 必须是 http(s) 地址" {
		t.Fatalf("bad base url error = %v", err)
	}
	if _, err := p.Save(ProviderInput{Model: strPtr("bad model")}); err == nil || err.Error() != "模型名不合法" {
		t.Fatalf("bad model error = %v", err)
	}
	if _, err := p.Save(ProviderInput{Proxy: strPtr("socks5://127.0.0.1:1080")}); err == nil {
		t.Fatal("expected invalid proxy error")
	}
}

func TestProviderModelsRequiresKey(t *testing.T) {
	t.Setenv("MOCK_AI", "")
	t.Setenv("AI_API_KEY", "")
	dir := t.TempDir()
	p := &Provider{}
	p.setDir(dir)
	if _, err := p.Models(); err == nil || err.Error() != "服务端未配置 AI_API_KEY" {
		t.Fatalf("models error = %v", err)
	}
}
