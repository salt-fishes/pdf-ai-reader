package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMcpStreamableClientAndToolset(t *testing.T) {
	var mu sync.Mutex
	var methods []string
	headerFailures := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-Test") != "yes" {
			mu.Lock()
			headerFailures = append(headerFailures, "custom header missing")
			mu.Unlock()
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		var req struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Method  string          `json:"method"`
			Params  map[string]any  `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		methods = append(methods, req.Method)
		mu.Unlock()
		switch req.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "sess-1")
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-03-26","capabilities":{"tools":{}},"serverInfo":{"name":"test","version":"1"}}}`, string(req.ID))
		case "notifications/initialized":
			if r.Header.Get("Mcp-Session-Id") != "sess-1" {
				mu.Lock()
				headerFailures = append(headerFailures, "session id missing on initialized notification")
				mu.Unlock()
			}
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			if r.Header.Get("Mcp-Session-Id") != "sess-1" {
				mu.Lock()
				headerFailures = append(headerFailures, "session id missing on tools/list")
				mu.Unlock()
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: message\n")
			fmt.Fprint(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/tools/list_changed\"}\n\n")
			fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":{\"tools\":[{\"name\":\"search\",\"description\":\"Search docs\",\"inputSchema\":{\"type\":\"object\",\"properties\":{\"q\":{\"type\":\"string\"}}},\"annotations\":{\"title\":\"Web Search\"}},{\"name\":\"bad/name\"}]}}\n\n", string(req.ID))
		case "tools/call":
			name, _ := req.Params["name"].(string)
			if name == "fail" {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32000,"message":"tool failed"}}`, string(req.ID))
				return
			}
			args, _ := req.Params["arguments"].(map[string]any)
			query, _ := args["q"].(string)
			w.Header().Set("Content-Type", "application/json")
			payload, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      json.RawMessage(req.ID),
				"result": map[string]any{
					"content": []any{map[string]any{"type": "text", "text": "found " + query}},
				},
			})
			w.Write(payload)
		default:
			http.Error(w, "unknown method "+req.Method, http.StatusBadRequest)
		}
	}))
	defer server.Close()

	srv := mcpServerSettings{
		ID:      "s_abc12345",
		Name:    "Demo",
		URL:     server.URL + "/mcp",
		Headers: map[string]string{"X-Test": "yes"},
		Enabled: true,
	}
	conn, err := connectMcpServer(srv)
	if err != nil {
		t.Fatal(err)
	}
	if len(conn.tools) != 2 {
		t.Fatalf("tools = %+v", conn.tools)
	}
	if conn.tools[0].Name != "mcp_sabc12345_search" || conn.tools[0].Label != "Web Search" || conn.tools[0].Description != "Search docs" {
		t.Fatalf("first tool = %+v", conn.tools[0])
	}
	if conn.tools[1].Name != "mcp_sabc12345_bad_name" {
		t.Fatalf("second tool = %+v", conn.tools[1])
	}
	result, err := conn.tools[0].Execute(context.Background(), map[string]any{"q": "cats"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "found cats" || result.Summary != "10 字" || result.IsError {
		t.Fatalf("execute result = %+v", result)
	}
	closeConnection(conn)

	labels, err := testMcpServer(context.Background(), srv)
	if err != nil {
		t.Fatal(err)
	}
	if len(labels) != 2 || labels[0] != "Web Search" || labels[1] != "bad/name" {
		t.Fatalf("labels = %v", labels)
	}

	// JSON-RPC errors surface as Go errors.
	client := newMcpClient(srv.URL, map[string]string{"X-Test": "yes"}, "test")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.initialize(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := client.callTool(ctx, "fail", nil); err == nil || err.Error() != "tool failed" {
		t.Fatalf("tool error = %v", err)
	}
	client.close()

	mu.Lock()
	defer mu.Unlock()
	if len(headerFailures) > 0 {
		t.Fatalf("header failures: %v", headerFailures)
	}
	wantMethods := []string{"initialize", "notifications/initialized", "tools/list", "tools/call", "initialize", "notifications/initialized", "tools/list", "initialize", "notifications/initialized", "tools/call"}
	if len(methods) != len(wantMethods) {
		t.Fatalf("methods = %v", methods)
	}
	for i := range wantMethods {
		if methods[i] != wantMethods[i] {
			t.Errorf("method[%d] = %q, want %q", i, methods[i], wantMethods[i])
		}
	}
}

func TestMcpToolsetWithSciverseAndServer(t *testing.T) {
	dir := t.TempDir()
	m := &Mcp{}
	m.setDir(dir)
	t.Setenv("MOCK_AI", "")
	servers := []McpServerInput{{Name: strPtr("Demo"), URL: strPtr("http://127.0.0.1:1/mcp")}}
	_, err := m.Save(McpConfigInput{
		Enabled: boolPtr(true),
		Sciverse: &McpSciverseInput{
			Enabled: boolPtr(true),
			Token:   strPtr("token-1234"),
		},
		Servers: &servers,
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := m.toolset(context.Background())
	// Sciverse tools are present even though the unreachable MCP server is skipped.
	if len(ts.tools) != 3 {
		t.Fatalf("tools = %d", len(ts.tools))
	}
	if !strings.Contains(ts.prompt, "[Sciverse 学术检索]") || !strings.Contains(ts.prompt, "[外部工具]") {
		t.Fatalf("prompt = %q", ts.prompt)
	}
	if _, ok := ts.find("sciverse_semantic_search"); !ok {
		t.Fatal("missing sciverse tool")
	}
}
