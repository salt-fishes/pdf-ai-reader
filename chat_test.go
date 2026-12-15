package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestEffortFieldsFor(t *testing.T) {
	deepseek := effortFieldsFor("https://api.deepseek.com", "high")
	if deepseek["reasoning_effort"] != "high" || deepseek["thinking"].(map[string]any)["type"] != "enabled" {
		t.Fatalf("deepseek high = %#v", deepseek)
	}
	none := effortFieldsFor("https://api.deepseek.com", "none")
	if none["thinking"].(map[string]any)["type"] != "disabled" || none["reasoning_effort"] != nil {
		t.Fatalf("deepseek none = %#v", none)
	}
	if fields := effortFieldsFor("https://api.deepseek.com", "none"); len(fields) != 1 {
		t.Fatalf("fields = %#v", fields)
	}
	// API key is not in the effort fields.
	other := effortFieldsFor("https://api.openai.com/v1", "low")
	if other["reasoning_effort"] != "low" || other["thinking"] != nil {
		t.Fatalf("openai low = %#v", other)
	}
	if fields := effortFieldsFor("https://api.openai.com/v1", "none"); len(fields) != 0 {
		t.Fatalf("openai none = %#v", fields)
	}
}

func TestReadSSE(t *testing.T) {
	input := "data: {\"a\":1}\r\n\r\n: comment\ndata: line1\ndata: line2\n\ndata: [DONE]\n\n"
	var blocks []string
	err := readSSE(context.Background(), strings.NewReader(input), func(data string) bool {
		blocks = append(blocks, data)
		return data != "[DONE]"
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 3 || blocks[0] != `{"a":1}` || blocks[1] != "line1\nline2" || blocks[2] != "[DONE]" {
		t.Fatalf("blocks = %#v", blocks)
	}
	// Trailing event without a blank line is still delivered.
	blocks = nil
	if err := readSSE(context.Background(), strings.NewReader("data: tail"), func(data string) bool {
		blocks = append(blocks, data)
		return true
	}); err != nil || len(blocks) != 1 || blocks[0] != "tail" {
		t.Fatalf("tail blocks = %#v err = %v", blocks, err)
	}
}

func TestMergeUsage(t *testing.T) {
	a := map[string]any{"prompt_tokens": float64(10), "nested": map[string]any{"a": float64(1), "onlyA": "x"}}
	b := map[string]any{"prompt_tokens": float64(5), "completion_tokens": float64(2), "nested": map[string]any{"a": float64(2), "b": float64(1)}}
	merged := mergeUsage(a, b).(map[string]any)
	if merged["prompt_tokens"] != float64(15) || merged["completion_tokens"] != float64(2) {
		t.Fatalf("merged = %#v", merged)
	}
	nested := merged["nested"].(map[string]any)
	if nested["a"] != float64(3) || nested["b"] != float64(1) || nested["onlyA"] != "x" {
		t.Fatalf("nested = %#v", nested)
	}
	if mergeUsage(nil, nil) != nil {
		t.Fatal("nil usage")
	}
}

func TestParseToolArgs(t *testing.T) {
	if args, err := parseToolArgs("  "); err != nil || len(args) != 0 {
		t.Fatalf("empty args = %v %v", args, err)
	}
	if args, err := parseToolArgs(`{"query":"abc"}`); err != nil || args["query"] != "abc" {
		t.Fatalf("valid args = %v %v", args, err)
	}
	if _, err := parseToolArgs(`[1,2]`); err == nil || err.Error() != "工具参数必须是 JSON 对象" {
		t.Fatalf("array error = %v", err)
	}
	if _, err := parseToolArgs(`{bad`); err == nil || err.Error() != "工具参数不是合法 JSON" {
		t.Fatalf("json error = %v", err)
	}
	preview := eventArgs(map[string]any{"text": strings.Repeat("x", 700)}).(map[string]any)
	if !strings.HasSuffix(preview["preview"].(string), "…") {
		t.Fatalf("preview = %#v", preview)
	}
}

func TestRunAgentChatToolLoop(t *testing.T) {
	var mu sync.Mutex
	requests := []map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var parsed map[string]any
		_ = json.Unmarshal(body, &parsed)
		mu.Lock()
		requests = append(requests, parsed)
		call := len(requests)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if call == 1 {
			io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"think \",\"content\":\"let me \"}}]}\n\n")
			io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"function\":{\"name\":\"echo\",\"arguments\":\"{\\\"msg\\\":\"}}]}}]}\n\n")
			io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"\\\"hi\\\"}\"}}]}}]}\n\n")
			io.WriteString(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2,\"nested\":{\"a\":1}}}\n\n")
			io.WriteString(w, "data: [DONE]\n\n")
			return
		}
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"done\"}}]}\n\n")
		io.WriteString(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":20,\"completion_tokens\":3,\"nested\":{\"a\":2,\"b\":1}}}\n\n")
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer server.Close()

	provider := &Provider{loaded: true, env: providerEnv{}, baseURL: server.URL, apiKey: "test", model: "m", clients: nil}
	ts := toolset{
		prompt: "tool prompt",
		tools: []toolDefinition{{
			Name:        "echo",
			Label:       "Echo",
			Description: "echo",
			InputSchema: map[string]any{"type": "object"},
			Execute: func(_ context.Context, args map[string]any) (toolResult, error) {
				return toolResult{Text: "echo:" + args["msg"].(string), Summary: "echoed"}, nil
			},
		}},
	}
	var events []ChatEvent
	err := runAgentChat(context.Background(), agentOptions{
		provider: provider,
		snapshot: provider.snapshot(),
		messages: []chatMessage{
			{Role: "system", Content: "base prompt"},
			{Role: "user", Content: "hello"},
		},
		model:        "m",
		effortFields: map[string]any{},
		toolset:      ts,
		emit:         func(ev ChatEvent) bool { events = append(events, ev); return true },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 2 {
		t.Fatalf("requests = %d", len(requests))
	}
	// First request must include tools and the augmented system prompt.
	firstMsgs := requests[0]["messages"].([]any)
	system := firstMsgs[0].(map[string]any)
	if system["content"] != "base prompt\n\ntool prompt" {
		t.Fatalf("system content = %q", system["content"])
	}
	if requests[0]["tool_choice"] != "auto" || requests[0]["tools"] == nil {
		t.Fatalf("first request = %#v", requests[0])
	}
	// Second request must carry the assistant tool call and the tool result.
	secondMsgs := requests[1]["messages"].([]any)
	if len(secondMsgs) != 4 {
		t.Fatalf("second messages = %#v", secondMsgs)
	}
	toolMsg := secondMsgs[3].(map[string]any)
	if toolMsg["role"] != "tool" || toolMsg["tool_call_id"] != "call_1" || toolMsg["content"] != "echo:hi" {
		t.Fatalf("tool message = %#v", toolMsg)
	}
	// Emitted events: reasoning, delta, tool start, tool end, delta, usage.
	var phases []string
	var usage any
	var text strings.Builder
	for _, ev := range events {
		switch ev.Type {
		case "delta":
			text.WriteString(ev.Text)
		case "tool":
			phases = append(phases, ev.Tool.Phase)
			if ev.Tool.Phase == "start" && ev.Tool.Label != "Echo" {
				t.Errorf("tool label = %q", ev.Tool.Label)
			}
		case "usage":
			usage = ev.Usage
		}
	}
	if text.String() != "let me done" {
		t.Fatalf("text = %q", text.String())
	}
	if len(phases) != 2 || phases[0] != "start" || phases[1] != "end" {
		t.Fatalf("tool phases = %v", phases)
	}
	merged := usage.(map[string]any)
	if merged["prompt_tokens"] != float64(30) || merged["completion_tokens"] != float64(5) {
		t.Fatalf("merged usage = %#v", merged)
	}
	if merged["nested"].(map[string]any)["b"] != float64(1) {
		t.Fatalf("nested usage = %#v", merged["nested"])
	}
}
