package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const maxChatImages = 4

// chatMessage is a validated entry of the chat history sent by the page.
type chatMessage struct {
	Role    string
	Content any
}

// validateMessages checks the loose JSON messages array: non-empty, at most
// 200 entries, roles limited to system/user/assistant and at most 4 images.
func validateMessages(raw any) ([]chatMessage, bool) {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 || len(items) > 200 {
		return nil, false
	}
	out := make([]chatMessage, 0, len(items))
	images := 0
	for _, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, false
		}
		role, _ := obj["role"].(string)
		if role != "system" && role != "user" && role != "assistant" {
			return nil, false
		}
		content := obj["content"]
		if parts, ok := content.([]any); ok {
			for _, part := range parts {
				if pm, ok := part.(map[string]any); ok {
					if kind, _ := pm["type"].(string); kind == "image_url" {
						images++
					}
				}
			}
		}
		out = append(out, chatMessage{Role: role, Content: content})
	}
	if images > maxChatImages {
		return nil, false
	}
	return out, true
}

// messageText extracts the plain text of a message's content, matching the
// old mock's behaviour for string and multi-part content.
func messageText(message chatMessage) string {
	if s, ok := message.Content.(string); ok {
		return s
	}
	parts, ok := message.Content.([]any)
	if !ok {
		return ""
	}
	texts := []string{}
	for _, part := range parts {
		pm, ok := part.(map[string]any)
		if !ok {
			continue
		}
		if kind, _ := pm["type"].(string); kind != "text" {
			continue
		}
		value := ""
		if raw, exists := pm["text"]; exists && raw != nil {
			value = fmt.Sprint(raw)
		}
		if value != "" {
			texts = append(texts, value)
		}
	}
	return strings.Join(texts, "\n")
}

var (
	mockPageRe     = regexp.MustCompile(`<<<PAGE (\d+)>>>`)
	mockSpaceRe    = regexp.MustCompile(`\s+`)
	mockDelay      = 24 * time.Millisecond
	mockChunkRunes = 14
)

// mockChatText builds the deterministic demo answer, including citations to
// the first pages found in the context.
func mockChatText(messages []chatMessage) string {
	contextParts := make([]string, 0, len(messages))
	for _, message := range messages {
		contextParts = append(contextParts, messageText(message))
	}
	contextText := strings.Join(contextParts, "\n")
	seen := map[string]bool{}
	uniquePages := []string{}
	for _, match := range mockPageRe.FindAllStringSubmatch(contextText, -1) {
		page := match[1]
		if !seen[page] {
			seen[page] = true
			uniquePages = append(uniquePages, page)
		}
	}
	lastUser := ""
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" {
			lastUser = messageText(messages[i])
			break
		}
	}
	question := []rune(mockSpaceRe.ReplaceAllString(lastUser, " "))
	if len(question) > 80 {
		question = question[:80]
	}
	cited := []string{"1"}
	if len(uniquePages) > 0 {
		cited = uniquePages
		if len(cited) > 2 {
			cited = cited[:2]
		}
	}
	displayQuestion := string(question)
	if displayQuestion == "" {
		displayQuestion = "当前内容"
	}
	second := ""
	if len(cited) > 1 {
		second = fmt.Sprintf(" 第 %s 页补充预算与缓存策略。[[p.%s]]", cited[1], cited[1])
	}
	lines := []string{
		fmt.Sprintf("这是本地 mock 模型对“%s”的回答，用来验证流式渲染、引用回跳与 token 计量。", displayQuestion),
		"",
		fmt.Sprintf("第 %s 页给出主要结论：默认只携带当前页，按需扩展。[[p.%s]]%s", cited[0], cited[0], second),
		"",
		"行内公式 $a^2+b^2=c^2$，行间公式：",
		"",
		"$$\\int_0^1 x^2\\,dx=\\frac{1}{3}$$",
		"",
		"\\[ \\nabla\\cdot\\mathbf{E}=\\frac{\\rho}{\\varepsilon_0} \\]",
	}
	filtered := make([]string, 0, len(lines))
	for i, line := range lines {
		if line == "" && i > 0 && lines[i-1] == "" {
			continue
		}
		filtered = append(filtered, line)
	}
	return strings.Join(filtered, "\n")
}

func mockUsage() map[string]any {
	return map[string]any{
		"prompt_tokens":            1480,
		"prompt_cache_hit_tokens":  1024,
		"prompt_cache_miss_tokens": 456,
		"completion_tokens":        186,
		"prompt_tokens_details":    map[string]any{"image_tokens": 0},
	}
}

// mockChatStream emits the same events as the old Node mock stream.
func mockChatStream(ctx context.Context, messages []chatMessage, emit func(ChatEvent)) {
	answer := mockChatText(messages)
	runes := []rune(answer)
	for start := 0; start < len(runes); start += mockChunkRunes {
		end := start + mockChunkRunes
		if end > len(runes) {
			end = len(runes)
		}
		if ctx.Err() != nil {
			return
		}
		emit(ChatEvent{Type: "delta", Text: string(runes[start:end])})
		if mockDelay > 0 {
			timer := time.NewTimer(mockDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
	emit(ChatEvent{Type: "usage", Usage: mockUsage()})
}
