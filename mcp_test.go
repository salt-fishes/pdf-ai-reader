package main

import (
	"context"
	"testing"
)

func TestSafeToolNameAndPrefix(t *testing.T) {
	if got := safeToolName("semantic search/v2!!"); got != "semantic_search_v2" {
		t.Fatalf("safeToolName = %q", got)
	}
	if got := safeToolName("___"); got != "tool" {
		t.Fatalf("empty safeToolName = %q", got)
	}
	long := safeToolName("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
	if len(long) != 47 {
		t.Fatalf("length = %d", len(long))
	}
	server := mcpServerSettings{ID: "s_abc12345"}
	got := prefixedToolName(server, "search")
	if got != "mcp_sabc12345_search" {
		t.Fatalf("prefixed = %q", got)
	}
}

func TestParseMcpSettingsData(t *testing.T) {
	settings := parseMcpSettingsData(map[string]any{
		"enabled": true,
		"sciverse": map[string]any{
			"enabled": true,
			"token":   "secret-token-1234",
			"prompt":  "  custom prompt  ",
		},
		"servers": []any{
			map[string]any{
				"id":      "bad id!",
				"name":    "  Demo  ",
				"url":     "https://example.com/mcp",
				"headers": map[string]any{"X-Token": "abc", "bad header": "x", "X-Big": string(make([]byte, 3000))},
				// enabled missing: defaults to true
			},
			map[string]any{"name": "no url"},
			map[string]any{"name": "ftp", "url": "ftp://example.com"},
		},
	})
	if !settings.Enabled || !settings.Sciverse.Enabled || settings.Sciverse.Token != "secret-token-1234" {
		t.Fatalf("settings = %+v", settings)
	}
	if settings.Sciverse.Prompt != "  custom prompt  " {
		t.Fatalf("prompt = %q", settings.Sciverse.Prompt)
	}
	if len(settings.Servers) != 1 {
		t.Fatalf("servers = %+v", settings.Servers)
	}
	server := settings.Servers[0]
	if server.ID == "bad id!" || !mcpIDRe.MatchString(server.ID) {
		t.Fatalf("invalid id not regenerated: %q", server.ID)
	}
	if server.Name != "Demo" || server.URL != "https://example.com/mcp" || !server.Enabled {
		t.Fatalf("server = %+v", server)
	}
	if len(server.Headers) != 1 || server.Headers["X-Token"] != "abc" {
		t.Fatalf("headers = %+v", server.Headers)
	}
	if empty := parseMcpSettingsData(nil); empty.Sciverse.Prompt != defaultSciversePrompt || empty.Servers == nil {
		t.Fatalf("defaults = %+v", empty)
	}
}

func TestMcpSaveAndPublicConfig(t *testing.T) {
	dir := t.TempDir()
	m := &Mcp{}
	m.setDir(dir)
	cfg, err := m.Config()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Enabled || cfg.Sciverse.HasToken || cfg.Sciverse.Prompt != defaultSciversePrompt || cfg.Servers == nil {
		t.Fatalf("default public config = %+v", cfg)
	}
	servers := []McpServerInput{
		{Name: strPtr("Demo"), URL: strPtr("https://example.com/mcp"), Headers: map[string]string{"Authorization": "Bearer x"}},
	}
	saved, err := m.Save(McpConfigInput{Enabled: boolPtr(true), Servers: &servers})
	if err != nil {
		t.Fatal(err)
	}
	if !saved.Enabled || len(saved.Servers) != 1 || saved.Servers[0].HeaderNames[0] != "Authorization" {
		t.Fatalf("saved = %+v", saved)
	}
	id := saved.Servers[0].ID
	if !mcpIDRe.MatchString(id) {
		t.Fatalf("server id = %q", id)
	}
	// Partial update keeping id and omitted fields.
	update := []McpServerInput{{ID: strPtr(id), Enabled: boolPtr(false)}}
	saved, err = m.Save(McpConfigInput{
		Sciverse: &McpSciverseInput{Token: strPtr("token-abcdef")},
		Servers:  &update,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Servers) != 1 || saved.Servers[0].Name != "Demo" || saved.Servers[0].Enabled {
		t.Fatalf("updated servers = %+v", saved.Servers)
	}
	if !saved.Sciverse.HasToken || saved.Sciverse.TokenHint != "cdef" {
		t.Fatalf("sciverse = %+v", saved.Sciverse)
	}
	// Clearing token and prompt fallback.
	saved, err = m.Save(McpConfigInput{Sciverse: &McpSciverseInput{ClearToken: boolPtr(true), Prompt: strPtr("   ")}})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Sciverse.HasToken || saved.Sciverse.Prompt != defaultSciversePrompt {
		t.Fatalf("cleared sciverse = %+v", saved.Sciverse)
	}
	// Reload from disk.
	reloaded := &Mcp{}
	reloaded.setDir(dir)
	cfg2, _ := reloaded.Config()
	if cfg2.Enabled != true || len(cfg2.Servers) != 1 || cfg2.Servers[0].ID != id {
		t.Fatalf("reloaded = %+v", cfg2)
	}
	// Limits.
	tooMany := make([]McpServerInput, 9)
	for i := range tooMany {
		tooMany[i] = McpServerInput{Name: strPtr("x"), URL: strPtr("https://example.com")}
	}
	if _, err := m.Save(McpConfigInput{Servers: &tooMany}); err == nil {
		t.Fatal("expected too many servers error")
	}
	bad := []McpServerInput{{Name: strPtr("bad"), URL: strPtr("ftp://example.com")}}
	if _, err := m.Save(McpConfigInput{Servers: &bad}); err == nil {
		t.Fatal("expected invalid server error")
	}
}

func TestExtractToolResult(t *testing.T) {
	res := extractToolResult([]byte(`{"content":[{"type":"text","text":"abc"},{"type":"text","text":"def"},{"type":"image"}]}`))
	if res.Text != "abc\n\ndef" || res.Summary != "8 字" || res.IsError {
		t.Fatalf("text result = %+v", res)
	}
	res = extractToolResult([]byte(`{"content":[{"type":"image"}],"isError":true}`))
	if res.Text != "（工具返回 1 张图片，当前只展示文本结果）" || res.Summary != "1 张图片" || !res.IsError {
		t.Fatalf("image result = %+v", res)
	}
	res = extractToolResult([]byte(`{"content":[]}`))
	if res.Text != "（工具没有返回文本内容）" || res.Summary != "0 张图片" {
		t.Fatalf("empty result = %+v", res)
	}
	if got := formatCountCN(1234567); got != "1,234,567" {
		t.Fatalf("formatCountCN = %q", got)
	}
}

func TestMcpToolsetDisabledAndInvalidate(t *testing.T) {
	m := &Mcp{}
	m.setDir(t.TempDir())
	if ts := m.toolset(context.Background()); len(ts.tools) != 0 || ts.prompt != "" {
		t.Fatalf("disabled toolset = %+v", ts)
	}
	m.invalidate()
}
