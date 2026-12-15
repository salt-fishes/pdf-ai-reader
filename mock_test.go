package main

import (
	"context"
	"strings"
	"testing"
)

func TestValidateMessages(t *testing.T) {
	valid := []any{
		map[string]any{"role": "system", "content": "rules"},
		map[string]any{"role": "user", "content": "hi"},
		map[string]any{"role": "assistant", "content": "hello"},
	}
	if msgs, ok := validateMessages(valid); !ok || len(msgs) != 3 {
		t.Fatalf("expected valid messages, got %v %v", msgs, ok)
	}
	bad := []any{
		nil,
		"nope",
		[]any{},
		[]any{map[string]any{"role": "tool", "content": "x"}},
		make([]any, 201),
	}
	for i, item := range bad {
		if _, ok := validateMessages(item); ok {
			t.Errorf("case %d should be rejected", i)
		}
	}
	images := []any{}
	for i := 0; i < 5; i++ {
		images = append(images, map[string]any{"type": "image_url"})
	}
	if _, ok := validateMessages([]any{map[string]any{"role": "user", "content": images}}); ok {
		t.Error("more than 4 images should be rejected")
	}
}

func TestMessageText(t *testing.T) {
	got := messageText(chatMessage{Role: "user", Content: []any{
		map[string]any{"type": "text", "text": "first"},
		map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:"}},
		map[string]any{"type": "text", "text": "second"},
	}})
	if got != "first\nsecond" {
		t.Fatalf("messageText = %q", got)
	}
	if messageText(chatMessage{Role: "user", Content: "plain"}) != "plain" {
		t.Fatal("string content")
	}
	if messageText(chatMessage{Role: "user", Content: 42}) != "" {
		t.Fatal("non-text content should be empty")
	}
}

func TestMockChatStream(t *testing.T) {
	oldDelay := mockDelay
	mockDelay = 0
	defer func() { mockDelay = oldDelay }()
	messages := []any{
		map[string]any{"role": "user", "content": "解释结论 <<<PAGE 5>>> 和 <<<PAGE 9>>>"},
	}
	parsed, ok := validateMessages(messages)
	if !ok {
		t.Fatal("validation failed")
	}
	var text strings.Builder
	var types []string
	var usage any
	mockChatStream(context.Background(), parsed, func(ev ChatEvent) {
		types = append(types, ev.Type)
		if ev.Type == "delta" {
			text.WriteString(ev.Text)
		}
		if ev.Type == "usage" {
			usage = ev.Usage
		}
	})
	answer := text.String()
	for _, want := range []string{"本地 mock 模型", "[[p.5]]", "[[p.9]]", "$$\\int_0^1 x^2", "\\nabla\\cdot"} {
		if !strings.Contains(answer, want) {
			t.Errorf("answer missing %q: %s", want, answer)
		}
	}
	if types[0] != "delta" || types[len(types)-1] != "usage" {
		t.Fatalf("event types = %v", types)
	}
	if usage == nil {
		t.Fatal("missing usage")
	}
	if types, ok := usage.(map[string]any); !ok || types["prompt_tokens"] != 1480 {
		t.Fatalf("usage = %#v", usage)
	}
}
