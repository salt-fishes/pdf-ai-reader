package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/netproxy"
)

const (
	mcpCacheMs         int64 = 60_000
	failureBackoffMs   int64 = 30_000
	mcpConnectMs             = 8_000
	mcpCallMs                = 20_000
	mcpProtocolVersion       = "2025-03-26"
)

var defaultHTTPClient = &http.Client{Transport: netproxy.Transport()}

// appVersion is set from mygo.App.Version at startup and identifies this
// client to MCP servers and the update check.
var appVersion = "0.16.2"

func clientVersion() string {
	if appVersion == "" {
		return "0.16.2"
	}
	return appVersion
}

func nowMillis() int64 { return time.Now().UnixMilli() }

// toolResult is what an external tool returns to the agent loop.
type toolResult struct {
	Text    string
	Summary string
	IsError bool
}

// toolDefinition is one external tool callable by the model.
type toolDefinition struct {
	Name        string
	Label       string
	Description string
	InputSchema map[string]any
	Execute     func(ctx context.Context, args map[string]any) (toolResult, error)
}

type toolset struct {
	tools  []toolDefinition
	prompt string
}

func (t toolset) find(name string) (toolDefinition, bool) {
	for _, tool := range t.tools {
		if tool.Name == name {
			return tool, true
		}
	}
	return toolDefinition{}, false
}

type mcpFailure struct {
	expires int64
	message string
}

type mcpCachedConnection struct {
	client  *mcpClient
	tools   []toolDefinition
	expires int64
}

func closeConnection(c *mcpCachedConnection) {
	if c != nil && c.client != nil {
		c.client.close()
	}
}

func parseAbsoluteHTTPURL(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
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
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String(), true
}

// ---- Minimal MCP Streamable HTTP client ----

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type mcpClient struct {
	mu        sync.Mutex
	endpoint  string
	headers   map[string]string
	sessionID string
	nextID    int
	version   string
	client    *http.Client
}

func newMcpClient(endpoint string, headers map[string]string, version string) *mcpClient {
	clone := map[string]string{}
	for k, v := range headers {
		clone[k] = v
	}
	return &mcpClient{endpoint: endpoint, headers: clone, version: version, client: defaultHTTPClient}
}

func (c *mcpClient) applyHeaders(req *http.Request) {
	for name, value := range c.headers {
		req.Header.Set(name, value)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	c.mu.Lock()
	sessionID := c.sessionID
	c.mu.Unlock()
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
}

func (c *mcpClient) post(ctx context.Context, payload any) (*http.Response, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	c.applyHeaders(req)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
		c.mu.Lock()
		c.sessionID = sid
		c.mu.Unlock()
	}
	return resp, nil
}

func (c *mcpClient) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	version := c.version
	c.mu.Unlock()
	payload := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		payload["params"] = params
	}
	resp, err := c.post(ctx, payload)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		text, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("MCP 服务器返回 %d：%s", resp.StatusCode, strings.TrimSpace(string(text)))
	}
	wantID := json.RawMessage(fmt.Sprintf("%d", id))
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(contentType, "text/event-stream") {
		var result json.RawMessage
		var rpcErr *rpcError
		found := false
		err := readSSE(ctx, resp.Body, func(data string) bool {
			trimmed := strings.TrimSpace(data)
			if trimmed == "" || trimmed == "[DONE]" {
				return true
			}
			var message rpcResponse
			if json.Unmarshal([]byte(trimmed), &message) != nil {
				return true
			}
			if len(message.ID) == 0 {
				return true
			}
			var gotID, wantNum any
			if json.Unmarshal(message.ID, &gotID) != nil {
				return true
			}
			if json.Unmarshal(wantID, &wantNum) != nil {
				return true
			}
			if fmt.Sprint(gotID) != fmt.Sprint(wantNum) {
				return true
			}
			found = true
			if message.Error != nil {
				rpcErr = message.Error
			} else {
				result = message.Result
			}
			return false
		})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if rpcErr != nil {
			return nil, errors.New(rpcErr.Message)
		}
		if !found {
			if err != nil {
				return nil, err
			}
			return nil, errors.New("MCP 服务器没有返回响应")
		}
		if len(result) == 0 {
			// The response may have been an error without a result.
			return nil, fmt.Errorf("MCP 服务器 %s 没有返回结果", method)
		}
		return result, nil
	}
	var message rpcResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16*1024*1024)).Decode(&message); err != nil {
		return nil, err
	}
	if message.Error != nil {
		return nil, errors.New(message.Error.Message)
	}
	_ = version
	return message.Result, nil
}

func (c *mcpClient) notify(ctx context.Context, method string) error {
	payload := map[string]any{"jsonrpc": "2.0", "method": method}
	resp, err := c.post(ctx, payload)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return fmt.Errorf("MCP 服务器返回 %d", resp.StatusCode)
}

func (c *mcpClient) initialize(ctx context.Context) error {
	_, err := c.call(ctx, "initialize", map[string]any{
		"protocolVersion": mcpProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo": map[string]any{
			"name":    "wenshu",
			"version": c.version,
		},
	})
	if err != nil {
		return err
	}
	return c.notify(ctx, "notifications/initialized")
}

type remoteMcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations *struct {
		Title string `json:"title"`
	} `json:"annotations"`
}

type listToolsResult struct {
	Tools      []remoteMcpTool `json:"tools"`
	NextCursor string          `json:"nextCursor"`
}

func (c *mcpClient) listTools(ctx context.Context) ([]remoteMcpTool, error) {
	var all []remoteMcpTool
	seen := map[string]bool{}
	cursor := ""
	for page := 0; page < 20; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := c.call(ctx, "tools/list", params)
		if err != nil {
			return nil, err
		}
		var result listToolsResult
		if err := json.Unmarshal(raw, &result); err != nil {
			return nil, fmt.Errorf("MCP tools/list 响应不合法：%v", err)
		}
		all = append(all, result.Tools...)
		if result.NextCursor == "" || seen[result.NextCursor] {
			break
		}
		seen[result.NextCursor] = true
		cursor = result.NextCursor
	}
	return all, nil
}

func (c *mcpClient) callTool(ctx context.Context, name string, args map[string]any) (json.RawMessage, error) {
	if args == nil {
		args = map[string]any{}
	}
	return c.call(ctx, "tools/call", map[string]any{"name": name, "arguments": args})
}

func (c *mcpClient) close() {
	c.mu.Lock()
	sessionID := c.sessionID
	c.mu.Unlock()
	if sessionID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.endpoint, nil)
	if err != nil {
		return
	}
	c.applyHeaders(req)
	resp, err := c.client.Do(req)
	if err == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		resp.Body.Close()
	}
}

// ---- Tool naming and result extraction ----

func safeToolName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	collapsed := []rune{}
	lastUnderscore := false
	for _, r := range b.String() {
		if r == '_' {
			if lastUnderscore {
				continue
			}
			lastUnderscore = true
		} else {
			lastUnderscore = false
		}
		collapsed = append(collapsed, r)
	}
	if len(collapsed) > 47 {
		collapsed = collapsed[:47]
	}
	value := strings.TrimRight(string(collapsed), "_")
	if value == "" {
		value = "tool"
	}
	return value
}

func prefixedToolName(server mcpServerSettings, name string) string {
	var idBuilder strings.Builder
	for _, r := range server.ID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			idBuilder.WriteRune(r)
		}
	}
	id := idBuilder.String()
	if len(id) > 12 {
		id = id[:12]
	}
	full := fmt.Sprintf("mcp_%s_%s", id, safeToolName(name))
	if len(full) > 64 {
		full = full[:64]
	}
	return full
}

func formatCountCN(value int) string {
	s := fmt.Sprintf("%d", value)
	if len(s) <= 3 {
		return s
	}
	var out []byte
	lead := len(s) % 3
	if lead == 0 {
		lead = 3
	}
	out = append(out, s[:lead]...)
	for i := lead; i < len(s); i += 3 {
		out = append(out, ',')
		out = append(out, s[i:i+3]...)
	}
	return string(out)
}

func extractToolResult(raw json.RawMessage) toolResult {
	var payload struct {
		Content []any `json:"content"`
		IsError bool  `json:"isError"`
	}
	_ = json.Unmarshal(raw, &payload)
	texts := []string{}
	images := 0
	for _, part := range payload.Content {
		item, ok := part.(map[string]any)
		if !ok {
			continue
		}
		switch item["type"] {
		case "text":
			if text, ok := item["text"].(string); ok {
				texts = append(texts, text)
			}
		case "image":
			images++
		}
	}
	text := strings.Join(texts, "\n\n")
	if text == "" {
		if images > 0 {
			text = fmt.Sprintf("（工具返回 %d 张图片，当前只展示文本结果）", images)
		} else {
			text = "（工具没有返回文本内容）"
		}
	}
	summary := fmt.Sprintf("%d 张图片", images)
	if len(texts) > 0 {
		summary = fmt.Sprintf("%s 字", formatCountCN(len([]rune(text))))
	}
	return toolResult{Text: text, Summary: summary, IsError: payload.IsError}
}

func connectMcpServer(server mcpServerSettings) (*mcpCachedConnection, error) {
	ctx, cancel := context.WithTimeout(context.Background(), mcpConnectMs*time.Millisecond)
	defer cancel()
	client := newMcpClient(server.URL, server.Headers, clientVersion())
	if err := client.initialize(ctx); err != nil {
		client.close()
		return nil, fmt.Errorf("连接 MCP 服务器失败：%v", err)
	}
	remoteTools, err := client.listTools(ctx)
	if err != nil {
		client.close()
		return nil, fmt.Errorf("读取 MCP 工具列表失败：%v", err)
	}
	tools := make([]toolDefinition, 0, len(remoteTools))
	for _, remote := range remoteTools {
		remoteName := remote.Name
		label := remoteName
		if remote.Annotations != nil && remote.Annotations.Title != "" {
			label = remote.Annotations.Title
		}
		description := remote.Description
		if description == "" {
			description = fmt.Sprintf("%s 提供的 %s 工具", server.Name, remoteName)
		}
		schema := remote.InputSchema
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		conn := client
		tools = append(tools, toolDefinition{
			Name:        prefixedToolName(server, remoteName),
			Label:       label,
			Description: description,
			InputSchema: schema,
			Execute: func(callCtx context.Context, args map[string]any) (toolResult, error) {
				callContext, cancel := context.WithTimeout(callCtx, mcpCallMs*time.Millisecond)
				defer cancel()
				raw, err := conn.callTool(callContext, remoteName, args)
				if err != nil {
					return toolResult{}, err
				}
				return extractToolResult(raw), nil
			},
		})
	}
	return &mcpCachedConnection{client: client, tools: tools, expires: nowMillis() + mcpCacheMs}, nil
}

func testMcpServer(ctx context.Context, server mcpServerSettings) ([]string, error) {
	connectCtx, cancel := context.WithTimeout(ctx, mcpConnectMs*time.Millisecond)
	defer cancel()
	client := newMcpClient(server.URL, server.Headers, clientVersion())
	defer client.close()
	if err := client.initialize(connectCtx); err != nil {
		return nil, fmt.Errorf("连接 MCP 服务器失败：%v", err)
	}
	remoteTools, err := client.listTools(connectCtx)
	if err != nil {
		return nil, fmt.Errorf("读取 MCP 工具列表失败：%v", err)
	}
	labels := make([]string, 0, len(remoteTools))
	for _, tool := range remoteTools {
		label := tool.Name
		if tool.Annotations != nil && tool.Annotations.Title != "" {
			label = tool.Annotations.Title
		}
		labels = append(labels, label)
	}
	return labels, nil
}
