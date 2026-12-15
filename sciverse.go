package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const sciverseBase = "https://api.sciverse.space"

// sciverseBaseURL is a variable so tests can point at a local server.
var sciverseBaseURL = sciverseBase

func sciverseRequest(ctx context.Context, path, method string, headers map[string]string, body any, token string) (map[string]any, error) {
	requestCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(requestCtx, method, sciverseBaseURL+path, reader)
	if err != nil {
		return nil, fmt.Errorf("无法连接 Sciverse：%v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, err := defaultHTTPClient.Do(req)
	if err != nil {
		if ctx.Err() != nil || requestCtx.Err() != nil {
			return nil, errors.New("Sciverse 请求已取消或超时")
		}
		return nil, fmt.Errorf("无法连接 Sciverse：%v", err)
	}
	defer resp.Body.Close()
	text, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	payload := map[string]any{}
	if len(text) > 0 {
		if err := json.Unmarshal(text, &payload); err != nil || payload == nil {
			payload = map[string]any{"raw": trimRunes(string(text), 500)}
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := ""
		if errObj, ok := payload["error"].(map[string]any); ok {
			detail = asString(errObj["message"])
		}
		if detail == "" {
			detail = asString(payload["message"])
		}
		if detail != "" {
			return nil, fmt.Errorf("Sciverse %d：%s", resp.StatusCode, detail)
		}
		return nil, fmt.Errorf("Sciverse %d", resp.StatusCode)
	}
	return payload, nil
}

func numberValue(value any) (float64, bool) {
	number, ok := value.(float64)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, false
	}
	return number, true
}

func numberOr(value any, fallback float64) float64 {
	if number, ok := numberValue(value); ok && number != 0 {
		return number
	}
	return fallback
}

func floatPtr(value any) *float64 {
	if number, ok := numberValue(value); ok {
		return &number
	}
	return nil
}

func arrayValue(value any) []any {
	if list, ok := value.([]any); ok {
		return list
	}
	return nil
}

func formatNumberValue(value float64) string {
	if value == math.Trunc(value) {
		return strconv.FormatInt(int64(value), 10)
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func compactHit(hit map[string]any) map[string]any {
	out := map[string]any{
		"title":   asString(hit["title"]),
		"doc_id":  asString(hit["doc_id"]),
		"chunk":   trimRunes(asString(hit["chunk"]), 1800),
		"venue":   asString(hit["publication_venue_name_unified"]),
		"authors": []any{},
	}
	if score, ok := numberValue(hit["score"]); ok {
		out["score"] = score
	}
	if page, ok := numberValue(hit["page_no"]); ok {
		out["page"] = page
	}
	if year, ok := numberValue(hit["publication_published_year"]); ok {
		out["year"] = year
	}
	if authors := arrayValue(hit["author"]); authors != nil {
		if len(authors) > 5 {
			authors = authors[:5]
		}
		out["authors"] = authors
	}
	return out
}

func sciverseTools(settings sciverseSettings) []toolDefinition {
	if !settings.Enabled || settings.Token == "" {
		return nil
	}
	semanticSearch := toolDefinition{
		Name:        "sciverse_semantic_search",
		Label:       "Sciverse 学术检索",
		Description: "检索 Sciverse 的论文全文证据片段。适合回答研究进展、方法对比、实验结论等需要外部文献证据的问题。返回标题、doc_id、片段、页码、年份与 venue。",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "自然语言检索问题，1–2048 字符，尽量具体",
				},
				"top_k": map[string]any{
					"type":        "integer",
					"minimum":     1,
					"maximum":     20,
					"description": "返回的证据片段数量，默认 8",
				},
				"year_from": map[string]any{
					"type":        "integer",
					"minimum":     1900,
					"maximum":     2100,
					"description": "只看该年份及以后发表的文献，可选",
				},
				"lang": map[string]any{
					"type":        "string",
					"enum":        []any{"zh", "en"},
					"description": "文献语言，可选",
				},
			},
			"required":             []any{"query"},
			"additionalProperties": false,
		},
		Execute: func(ctx context.Context, args map[string]any) (toolResult, error) {
			query := strings.TrimSpace(asString(args["query"]))
			if query == "" {
				return toolResult{}, errors.New("query 不能为空")
			}
			topK := math.Min(20, math.Max(1, math.Round(numberOr(args["top_k"], 8))))
			filters := map[string]any{}
			if yearFrom, ok := numberValue(args["year_from"]); ok && yearFrom != 0 {
				filters["publication_published_year"] = map[string]any{"gte": yearFrom}
			}
			lang := asString(args["lang"])
			if lang == "zh" || lang == "en" {
				filters["lang"] = lang
			}
			payload, err := sciverseRequest(ctx, "/agentic-search", http.MethodPost, nil, map[string]any{
				"query":   query,
				"top_k":   int(topK),
				"filters": filters,
			}, settings.Token)
			if err != nil {
				return toolResult{}, err
			}
			rawHits := arrayValue(payload["hits"])
			hits := make([]map[string]any, 0, len(rawHits))
			for _, item := range rawHits {
				if hit, ok := item.(map[string]any); ok {
					hits = append(hits, compactHit(hit))
				}
			}
			result := map[string]any{
				"query": query,
				"count": len(hits),
				"hits":  hits,
			}
			encoded, _ := json.MarshalIndent(result, "", "  ")
			summary := "没有检索到证据"
			if len(hits) > 0 {
				summary = fmt.Sprintf("%d 条证据", len(hits))
			}
			return toolResult{Text: string(encoded), Summary: summary}, nil
		},
	}

	readContent := toolDefinition{
		Name:        "sciverse_read_content",
		Label:       "Sciverse 读取全文",
		Description: "按 doc_id 读取 Sciverse 论文全文的字符切片。先用 sciverse_semantic_search 获得 doc_id；用 offset 与 next_offset 继续读取。",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"doc_id": map[string]any{"type": "string", "description": "semantic_search 返回的 doc_id"},
				"offset": map[string]any{
					"type":        "integer",
					"minimum":     0,
					"description": "起始字符偏移，默认 0",
				},
				"limit": map[string]any{
					"type":        "integer",
					"minimum":     1,
					"maximum":     12000,
					"description": "本次读取的最大字符数，默认 4000",
				},
			},
			"required":             []any{"doc_id"},
			"additionalProperties": false,
		},
		Execute: func(ctx context.Context, args map[string]any) (toolResult, error) {
			docID := strings.TrimSpace(asString(args["doc_id"]))
			if docID == "" {
				return toolResult{}, errors.New("doc_id 不能为空")
			}
			offset := math.Max(0, math.Round(numberOr(args["offset"], 0)))
			limit := math.Min(12000, math.Max(200, math.Round(numberOr(args["limit"], 4000))))
			query := url.Values{}
			query.Set("doc_id", docID)
			query.Set("offset", strconv.Itoa(int(offset)))
			query.Set("limit", strconv.Itoa(int(limit)))
			payload, err := sciverseRequest(ctx, "/content?"+query.Encode(), http.MethodGet, nil, nil, settings.Token)
			if err != nil {
				return toolResult{}, err
			}
			body := asString(payload["text"])
			more, _ := payload["more"].(bool)
			result := map[string]any{
				"doc_id": docID,
				"offset": int(offset),
				"text":   body,
				"more":   more,
			}
			if value, ok := numberValue(payload["text_length"]); ok {
				result["text_length"] = value
			}
			if value, ok := numberValue(payload["next_offset"]); ok {
				result["next_offset"] = value
			}
			encoded, _ := json.MarshalIndent(result, "", "  ")
			summary := fmt.Sprintf("%s 字", formatCountCN(len([]rune(body))))
			if more {
				summary += "，还有后续"
			}
			return toolResult{Text: string(encoded), Summary: summary}, nil
		},
	}

	relations := toolDefinition{
		Name:        "sciverse_paper_relations",
		Label:       "Sciverse 引用关系",
		Description: "查询论文的引用、被引或相关工作。需要论文的 unique_id（通常形如 paper:10.xxxx/...）；doc_id 不能用于此工具。",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"unique_id": map[string]any{"type": "string", "description": "论文 unique_id，例如 paper:10.1038/..."},
				"relation": map[string]any{
					"type":        "string",
					"enum":        []any{"CITATIONS", "REFERENCES", "RELATED_WORKS"},
					"description": "CITATIONS=被引，REFERENCES=参考文献，RELATED_WORKS=相关工作",
				},
				"page": map[string]any{"type": "integer", "minimum": 1, "description": "页码，默认 1"},
				"page_size": map[string]any{
					"type":        "integer",
					"minimum":     1,
					"maximum":     50,
					"description": "每页数量，默认 20",
				},
			},
			"required":             []any{"unique_id", "relation"},
			"additionalProperties": false,
		},
		Execute: func(ctx context.Context, args map[string]any) (toolResult, error) {
			uniqueID := strings.TrimSpace(asString(args["unique_id"]))
			relation := strings.ToUpper(asString(args["relation"]))
			if uniqueID == "" {
				return toolResult{}, errors.New("unique_id 不能为空")
			}
			if relation != "CITATIONS" && relation != "REFERENCES" && relation != "RELATED_WORKS" {
				return toolResult{}, errors.New("relation 必须是 CITATIONS / REFERENCES / RELATED_WORKS")
			}
			page := math.Max(1, math.Round(numberOr(args["page"], 1)))
			pageSize := math.Min(50, math.Max(1, math.Round(numberOr(args["page_size"], 20))))
			payload, err := sciverseRequest(ctx, "/meta-paper-relations", http.MethodPost, nil, map[string]any{
				"unique_id": uniqueID,
				"relation":  relation,
				"page":      int(page),
				"page_size": int(pageSize),
			}, settings.Token)
			if err != nil {
				return toolResult{}, err
			}
			items := make([]map[string]any, 0)
			for _, item := range arrayValue(payload["items"]) {
				row, ok := item.(map[string]any)
				if !ok {
					continue
				}
				items = append(items, map[string]any{
					"id":      asString(row["id"]),
					"id_type": asString(row["id_type"]),
					"title":   asString(row["title"]),
				})
			}
			result := map[string]any{
				"unique_id": uniqueID,
				"relation":  relation,
				"page":      int(page),
				"items":     items,
			}
			if value, ok := numberValue(payload["total_count"]); ok {
				result["total_count"] = value
			}
			if value, ok := numberValue(payload["total_pages"]); ok {
				result["total_pages"] = value
			}
			encoded, _ := json.MarshalIndent(result, "", "  ")
			total := float64(len(items))
			if value, ok := numberValue(payload["total_count"]); ok {
				total = value
			}
			return toolResult{Text: string(encoded), Summary: fmt.Sprintf("%s 条关系", formatNumberValue(total))}, nil
		},
	}

	return []toolDefinition{semanticSearch, readContent, relations}
}

func testSciverseAPI(ctx context.Context, token string) ([]string, error) {
	payload, err := sciverseRequest(ctx, "/agentic-search", http.MethodPost, nil, map[string]any{
		"query": "science",
		"top_k": 1,
	}, token)
	if err != nil {
		return nil, err
	}
	return []string{fmt.Sprintf("连接成功，测试检索返回 %d 条结果", len(arrayValue(payload["hits"])))}, nil
}
