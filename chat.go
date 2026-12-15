package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

const (
	agentMaxToolRounds = 3
	agentMaxResultLen  = 120_000
	agentMaxEventArgs  = 600
)

// ChatRequest is one turn sent from the assistant panel.
type ChatRequest struct {
	Messages     any    `json:"messages"`
	Model        string `json:"model,omitempty"`
	Effort       string `json:"effort,omitempty"`
	DocumentOnly bool   `json:"documentOnly,omitempty"`
}

// ApiError is a structured error the assistant panel knows how to display.
type ApiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
	Status  int    `json:"status,omitempty"`
}

// ToolTrace is one tool card update emitted while the model calls tools.
type ToolTrace struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Label      string `json:"label"`
	Phase      string `json:"phase"`
	Args       any    `json:"args,omitempty"`
	Summary    string `json:"summary,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
	Error      string `json:"error,omitempty"`
}

// ChatEvent is one value streamed through the chat channel.
type ChatEvent struct {
	Type  string     `json:"type"` // delta, reasoning, usage, tool, error, done
	Text  string     `json:"text,omitempty"`
	Usage any        `json:"usage,omitempty"`
	Tool  *ToolTrace `json:"tool,omitempty"`
	Error *ApiError  `json:"error,omitempty"`
}

// Chat streams model answers to the assistant panel.
type Chat struct {
	provider *Provider
	mcp      *Mcp
}

var effortFieldRe = regexp.MustCompile(`(?i)deepseek`)

func effortFieldsFor(baseURL, effort string) map[string]any {
	fields := map[string]any{}
	if effort == "" {
		return fields
	}
	if effortFieldRe.MatchString(baseURL) {
		if effort == "none" {
			fields["thinking"] = map[string]any{"type": "disabled"}
		} else {
			fields["thinking"] = map[string]any{"type": "enabled"}
			fields["reasoning_effort"] = effort
		}
		return fields
	}
	if effort != "none" {
		fields["reasoning_effort"] = effort
	}
	return fields
}

func validEffort(effort string) bool {
	switch effort {
	case "", "none", "low", "high", "max":
		return true
	}
	return false
}

// Stream runs one chat turn and sends events to the page through a MyGo
// channel. Expected failures are delivered as an error event so the page can
// show the same codes and hints as before.
func (c *Chat) Stream(ctx context.Context, req ChatRequest, events *mygo.Channel[ChatEvent]) error {
	provider := c.provider
	provider.ensureLoaded()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	sendFailed := false
	emit := func(event ChatEvent) bool {
		if sendFailed {
			return false
		}
		if err := events.Send(event); err != nil {
			sendFailed = true
			cancel()
			return false
		}
		return true
	}
	fail := func(code, message, hint string, status int) error {
		emit(ChatEvent{Type: "error", Error: &ApiError{Code: code, Message: message, Hint: hint, Status: status}})
		return nil
	}

	s := provider.snapshot()
	if s.apiKey == "" && !s.mock {
		return fail("missing_key", "服务端未配置 AI_API_KEY", "在设置 → 模型服务中填入密钥", 503)
	}
	messages, ok := validateMessages(req.Messages)
	if !ok {
		return fail("invalid_messages", "messages 结构不合法", "仅支持 system/user/assistant，最多 4 张图片", 400)
	}
	if s.mock {
		mockChatStream(ctx, messages, func(event ChatEvent) { emit(event) })
		if !sendFailed {
			emit(ChatEvent{Type: "done"})
		}
		return nil
	}

	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = s.model
	}
	if !modelNameRe.MatchString(model) {
		return fail("invalid_model", "模型名不合法", "", 400)
	}
	if len(s.modelAllow) > 0 && !containsString(s.modelAllow, model) {
		return fail("model_not_allowed", "该模型不在允许列表内", "", 400)
	}
	if len(s.modelAllow) == 0 && model != s.model {
		return fail("model_not_allowed", "服务端只允许使用配置中的模型", "如需切换，请设置模型允许列表", 400)
	}
	if !validEffort(req.Effort) {
		return fail("invalid_effort", "思考强度不合法", "可选 none / low / high / max", 400)
	}
	effortFields := effortFieldsFor(s.baseURL, req.Effort)

	toolset := toolset{}
	if !req.DocumentOnly && c.mcp != nil {
		toolset = c.mcp.toolset(ctx)
	}
	if len(toolset.tools) > 0 {
		err := runAgentChat(ctx, agentOptions{
			provider:     provider,
			snapshot:     s,
			messages:     messages,
			model:        model,
			effortFields: effortFields,
			toolset:      toolset,
			emit:         emit,
		})
		if err != nil && !sendFailed && ctx.Err() == nil {
			emit(ChatEvent{Type: "error", Error: &ApiError{Code: "mcp_agent_error", Message: err.Error()}})
		}
		if !sendFailed {
			emit(ChatEvent{Type: "done"})
		}
		return nil
	}

	body := map[string]any{
		"model":          model,
		"messages":       req.Messages,
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	}
	for key, value := range effortFields {
		body[key] = value
	}
	upstream, err := postUpstreamChat(ctx, provider, s, body)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fail("network_error", "无法连接模型服务", err.Error(), 502)
	}
	defer upstream.Body.Close()
	if upstream.StatusCode < 200 || upstream.StatusCode >= 300 {
		text, _ := io.ReadAll(io.LimitReader(upstream.Body, 64*1024))
		message := fmt.Sprintf("上游返回 %d", upstream.StatusCode)
		var parsed struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(text, &parsed) == nil && parsed.Error.Message != "" {
			message = parsed.Error.Message
		} else if len(text) > 0 && json.Unmarshal(text, &parsed) != nil {
			trimmed := []rune(string(text))
			if len(trimmed) > 300 {
				trimmed = trimmed[:300]
			}
			if len(trimmed) > 0 {
				message = string(trimmed)
			}
		}
		return fail("upstream_error", message, "检查密钥、模型名与额度", upstream.StatusCode)
	}

	var streamErr *ApiError
	readErr := readSSE(ctx, upstream.Body, func(data string) bool {
		trimmed := strings.TrimSpace(data)
		if trimmed == "" {
			return true
		}
		if trimmed == "[DONE]" {
			return false
		}
		var chunk sseChunk
		if err := json.Unmarshal([]byte(trimmed), &chunk); err != nil {
			return true
		}
		if chunk.Error != nil {
			code := "upstream_error"
			if s, ok := chunk.Error.Code.(string); ok && s != "" {
				code = s
			} else if chunk.Error.Type != "" {
				code = chunk.Error.Type
			}
			message := chunk.Error.Message
			if message == "" {
				message = "模型返回错误"
			}
			streamErr = &ApiError{Code: code, Message: message}
			return false
		}
		if len(chunk.Choices) > 0 {
			delta := chunk.Choices[0].Delta
			if delta.ReasoningContent != "" {
				if !emit(ChatEvent{Type: "reasoning", Text: delta.ReasoningContent}) {
					return false
				}
			}
			if delta.Content != "" {
				if !emit(ChatEvent{Type: "delta", Text: delta.Content}) {
					return false
				}
			}
		}
		if usageValue(chunk.Usage) != nil {
			if !emit(ChatEvent{Type: "usage", Usage: usageValue(chunk.Usage)}) {
				return false
			}
		}
		return true
	})
	if ctx.Err() != nil {
		return nil
	}
	if streamErr != nil {
		emit(ChatEvent{Type: "error", Error: streamErr})
		return nil
	}
	if readErr != nil {
		emit(ChatEvent{Type: "error", Error: &ApiError{Code: "network_error", Message: "数据流中断", Hint: "检查代理日志或重试"}})
		return nil
	}
	emit(ChatEvent{Type: "done"})
	return nil
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

type sseError struct {
	Message string `json:"message"`
	Code    any    `json:"code"`
	Type    string `json:"type"`
}

type sseDelta struct {
	Content          string `json:"content"`
	ReasoningContent string `json:"reasoning_content"`
}

type sseChoice struct {
	Delta sseDelta `json:"delta"`
}

type sseToolCallDelta struct {
	Index    *int   `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type sseChunk struct {
	Choices []struct {
		Delta struct {
			Content          string             `json:"content"`
			ReasoningContent string             `json:"reasoning_content"`
			ToolCalls        []sseToolCallDelta `json:"tool_calls"`
		} `json:"delta"`
	} `json:"choices"`
	Usage json.RawMessage `json:"usage"`
	Error *sseError       `json:"error"`
}

func usageValue(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return nil
	}
	return value
}

// readSSE reads server-sent events from r and calls onData with each event's
// joined data payload. Returning false from onData stops reading.
func readSSE(ctx context.Context, r io.Reader, onData func(string) bool) error {
	reader := bufio.NewReaderSize(r, 64*1024)
	dataLines := []string{}
	flush := func() bool {
		if len(dataLines) == 0 {
			return true
		}
		data := strings.Join(dataLines, "\n")
		dataLines = dataLines[:0]
		return onData(strings.TrimSpace(data))
	}
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				if !flush() {
					return nil
				}
			} else if strings.HasPrefix(line, "data:") {
				value := line[5:]
				dataLines = append(dataLines, strings.TrimLeft(value, " \t"))
			}
		}
		if err != nil {
			if !flush() {
				return nil
			}
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func postUpstreamChat(ctx context.Context, provider *Provider, s providerSnapshot, body any) (*http.Response, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+"/chat/completions", strings.NewReader(string(payload)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	return provider.httpClient().Do(req)
}

// ---- Agent tool loop ----

type upstreamToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type upstreamToolCallOut struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type agentTurn struct {
	Text      string
	ToolCalls []upstreamToolCall
	Usage     any
}

type agentOptions struct {
	provider     *Provider
	snapshot     providerSnapshot
	messages     []chatMessage
	model        string
	effortFields map[string]any
	toolset      toolset
	emit         func(ChatEvent) bool
}

func mergeUsage(total any, next any) any {
	nextMap, ok := next.(map[string]any)
	if !ok || nextMap == nil {
		return total
	}
	totalMap, ok := total.(map[string]any)
	if !ok || totalMap == nil {
		return next
	}
	merged := make(map[string]any, len(totalMap))
	for k, v := range totalMap {
		merged[k] = v
	}
	for key, value := range nextMap {
		if number, ok := value.(float64); ok {
			if existing, ok := merged[key].(float64); ok {
				merged[key] = existing + number
				continue
			}
		}
		if obj, ok := value.(map[string]any); ok && obj != nil {
			merged[key] = mergeUsage(merged[key], value)
			continue
		}
		if _, exists := merged[key]; !exists {
			merged[key] = value
		}
	}
	return merged
}

func truncateRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max]) + "\n…（结果已截断）"
}

func parseToolArgs(raw string) (map[string]any, error) {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}, nil
	}
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return nil, errors.New("工具参数不是合法 JSON")
	}
	obj, ok := value.(map[string]any)
	if !ok || obj == nil {
		return nil, errors.New("工具参数必须是 JSON 对象")
	}
	return obj, nil
}

func eventArgs(value map[string]any) any {
	serialized, err := json.Marshal(value)
	if err != nil {
		return value
	}
	runes := []rune(string(serialized))
	if len(runes) > agentMaxEventArgs {
		return map[string]any{"preview": string(runes[:agentMaxEventArgs]) + "…"}
	}
	return value
}

func toOpenAITools(tools []toolDefinition) []map[string]any {
	out := make([]map[string]any, 0, len(tools))
	for _, tool := range tools {
		schema := tool.InputSchema
		if schema == nil {
			schema = map[string]any{}
		}
		out = append(out, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        tool.Name,
				"description": tool.Description,
				"parameters":  schema,
			},
		})
	}
	return out
}

func consumeAgentTurn(ctx context.Context, body io.Reader, emit func(ChatEvent) bool) (agentTurn, error) {
	turn := agentTurn{}
	calls := map[int]*upstreamToolCall{}
	var streamErr error
	readErr := readSSE(ctx, body, func(data string) bool {
		trimmed := strings.TrimSpace(data)
		if trimmed == "" || trimmed == "[DONE]" {
			return true
		}
		var chunk sseChunk
		if err := json.Unmarshal([]byte(trimmed), &chunk); err != nil {
			return true
		}
		if chunk.Error != nil {
			message := chunk.Error.Message
			if message == "" {
				message = "模型返回错误"
			}
			streamErr = errors.New(message)
			return false
		}
		if len(chunk.Choices) > 0 {
			delta := chunk.Choices[0].Delta
			if delta.ReasoningContent != "" {
				if !emit(ChatEvent{Type: "reasoning", Text: delta.ReasoningContent}) {
					return false
				}
			}
			if delta.Content != "" {
				turn.Text += delta.Content
				if !emit(ChatEvent{Type: "delta", Text: delta.Content}) {
					return false
				}
			}
			for fallbackIndex, raw := range delta.ToolCalls {
				index := fallbackIndex
				if raw.Index != nil {
					index = *raw.Index
				}
				slot, ok := calls[index]
				if !ok {
					slot = &upstreamToolCall{ID: fmt.Sprintf("call_%d", index), Type: "function"}
					calls[index] = slot
				}
				if raw.ID != "" {
					slot.ID = raw.ID
				}
				if raw.Function.Name != "" {
					slot.Function.Name += raw.Function.Name
				}
				if raw.Function.Arguments != "" {
					slot.Function.Arguments += raw.Function.Arguments
				}
			}
		}
		if usage := usageValue(chunk.Usage); usage != nil {
			turn.Usage = usage
		}
		return true
	})
	if ctx.Err() != nil {
		return turn, ctx.Err()
	}
	if streamErr != nil {
		return turn, streamErr
	}
	if readErr != nil {
		return turn, readErr
	}
	indexes := make([]int, 0, len(calls))
	for index := range calls {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	for _, index := range indexes {
		call := calls[index]
		if strings.TrimSpace(call.Function.Name) != "" {
			turn.ToolCalls = append(turn.ToolCalls, *call)
		}
	}
	return turn, nil
}

func agentUpstreamError(resp *http.Response) error {
	message := fmt.Sprintf("模型服务返回 %d", resp.StatusCode)
	text, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if len(text) > 0 {
		var parsed struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(text, &parsed); err == nil {
			if parsed.Error.Message != "" {
				message = parsed.Error.Message
			}
		} else {
			runes := []rune(string(text))
			if len(runes) > 300 {
				runes = runes[:300]
			}
			message = fmt.Sprintf("%s：%s", message, string(runes))
		}
	}
	return errors.New(message)
}

func runAgentChat(ctx context.Context, opts agentOptions) error {
	tools := toOpenAITools(opts.toolset.tools)
	if len(tools) == 0 {
		return errors.New("没有可用的外部工具")
	}
	upstream := make([]map[string]any, 0, len(opts.messages)+4)
	for _, message := range opts.messages {
		upstream = append(upstream, map[string]any{"role": message.Role, "content": message.Content})
	}
	systemIndex := -1
	for i, message := range upstream {
		if message["role"] == "system" {
			systemIndex = i
			break
		}
	}
	if systemIndex >= 0 {
		existing := ""
		if text, ok := upstream[systemIndex]["content"].(string); ok {
			existing = text
		}
		upstream[systemIndex]["content"] = existing + "\n\n" + opts.toolset.prompt
	} else {
		upstream = append([]map[string]any{{"role": "system", "content": opts.toolset.prompt}}, upstream...)
	}

	var totalUsage any
	for round := 0; round <= agentMaxToolRounds; round++ {
		forceAnswer := round == agentMaxToolRounds
		body := map[string]any{
			"model":          opts.model,
			"messages":       upstream,
			"stream":         true,
			"stream_options": map[string]any{"include_usage": true},
			"tools":          tools,
			"tool_choice":    "auto",
		}
		if forceAnswer {
			body["tool_choice"] = "none"
		}
		for key, value := range opts.effortFields {
			body[key] = value
		}
		resp, err := postUpstreamChat(ctx, opts.provider, opts.snapshot, body)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("无法连接模型服务：%v", err)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			upstreamErr := agentUpstreamError(resp)
			resp.Body.Close()
			return upstreamErr
		}
		turn, err := consumeAgentTurn(ctx, resp.Body, opts.emit)
		resp.Body.Close()
		if err != nil {
			return err
		}
		totalUsage = mergeUsage(totalUsage, turn.Usage)
		if len(turn.ToolCalls) == 0 {
			if strings.TrimSpace(turn.Text) == "" && forceAnswer {
				return errors.New("模型没有返回最终回答")
			}
			if totalUsage != nil {
				opts.emit(ChatEvent{Type: "usage", Usage: totalUsage})
			}
			return nil
		}
		if forceAnswer {
			return errors.New("模型在最终回答阶段仍请求外部工具，已停止本轮生成")
		}
		callOuts := make([]map[string]any, 0, len(turn.ToolCalls))
		for _, call := range turn.ToolCalls {
			callOuts = append(callOuts, map[string]any{
				"id":   call.ID,
				"type": "function",
				"function": map[string]any{
					"name":      call.Function.Name,
					"arguments": call.Function.Arguments,
				},
			})
		}
		var assistantContent any
		if turn.Text != "" {
			assistantContent = turn.Text
		}
		upstream = append(upstream, map[string]any{
			"role":       "assistant",
			"content":    assistantContent,
			"tool_calls": callOuts,
		})

		for _, call := range turn.ToolCalls {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			tool, found := opts.toolset.find(call.Function.Name)
			parsed, parseErr := parseToolArgs(call.Function.Arguments)
			label := call.Function.Name
			if found {
				label = tool.Label
			}
			var argsForEvent any
			if parseErr == nil {
				argsForEvent = eventArgs(parsed)
			} else {
				raw := []rune(call.Function.Arguments)
				if len(raw) > 300 {
					raw = raw[:300]
				}
				argsForEvent = map[string]any{"raw": string(raw)}
			}
			started := time.Now()
			opts.emit(ChatEvent{Type: "tool", Tool: &ToolTrace{
				ID:    call.ID,
				Name:  call.Function.Name,
				Label: label,
				Phase: "start",
				Args:  argsForEvent,
			}})

			var resultText string
			if !found {
				message := "未知工具：" + call.Function.Name
				resultText = "工具执行失败：" + message
				opts.emit(ChatEvent{Type: "tool", Tool: &ToolTrace{
					ID:         call.ID,
					Name:       call.Function.Name,
					Label:      label,
					Phase:      "error",
					DurationMs: time.Since(started).Milliseconds(),
					Error:      message,
				}})
			} else if parseErr != nil {
				message := parseErr.Error()
				resultText = "工具执行失败：" + message
				opts.emit(ChatEvent{Type: "tool", Tool: &ToolTrace{
					ID:         call.ID,
					Name:       call.Function.Name,
					Label:      label,
					Phase:      "error",
					DurationMs: time.Since(started).Milliseconds(),
					Error:      message,
				}})
			} else {
				result, err := tool.Execute(ctx, parsed)
				if err != nil {
					if ctx.Err() != nil {
						return ctx.Err()
					}
					message := err.Error()
					resultText = "工具执行失败：" + message
					opts.emit(ChatEvent{Type: "tool", Tool: &ToolTrace{
						ID:         call.ID,
						Name:       call.Function.Name,
						Label:      label,
						Phase:      "error",
						DurationMs: time.Since(started).Milliseconds(),
						Error:      trimRunes(message, 300),
					}})
				} else {
					resultText = truncateRunes(result.Text, agentMaxResultLen)
					phase := "end"
					errText := ""
					if result.IsError {
						phase = "error"
						errText = trimRunes(result.Text, 300)
					}
					opts.emit(ChatEvent{Type: "tool", Tool: &ToolTrace{
						ID:         call.ID,
						Name:       call.Function.Name,
						Label:      label,
						Phase:      phase,
						Summary:    result.Summary,
						DurationMs: time.Since(started).Milliseconds(),
						Error:      errText,
					}})
				}
			}
			upstream = append(upstream, map[string]any{
				"role":         "tool",
				"tool_call_id": call.ID,
				"content":      truncateRunes(resultText, agentMaxResultLen),
			})
		}
	}
	return errors.New("工具调用轮次超过上限")
}

func trimRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}
