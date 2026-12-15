package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestSciverseTools(t *testing.T) {
	var mu sync.Mutex
	var searchBodies []map[string]any
	var auths []string
	var contentQuery string
	var relationsBody map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auths = append(auths, r.Header.Get("Authorization"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/agentic-search":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			searchBodies = append(searchBodies, body)
			mu.Unlock()
			if query, _ := body["query"].(string); query == "science" {
				io := `{"hits":[{"title":"S"}]}`
				_, _ = w.Write([]byte(io))
				return
			}
			payload, _ := json.Marshal(map[string]any{
				"hits": []any{map[string]any{
					"title":                          "Paper",
					"doc_id":                         "d1",
					"chunk":                          strings.Repeat("字", 2000),
					"score":                          0.9,
					"page_no":                        3,
					"publication_published_year":     2024,
					"publication_venue_name_unified": "Nature",
					"author":                         []any{"A", "B", "C", "D", "E", "F"},
				}},
			})
			_, _ = w.Write(payload)
		case "/content":
			mu.Lock()
			contentQuery = r.URL.RawQuery
			mu.Unlock()
			_, _ = w.Write([]byte(`{"text":"hello","text_length":5,"next_offset":5,"more":true}`))
		case "/meta-paper-relations":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			relationsBody = body
			mu.Unlock()
			_, _ = w.Write([]byte(`{"items":[{"id":"1","id_type":"doi","title":"T1"},{"id":"2","id_type":"doi","title":"T2"}],"total_count":2,"total_pages":1}`))
		case "/fail":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":{"message":"boom"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	oldBase := sciverseBaseURL
	sciverseBaseURL = server.URL
	defer func() { sciverseBaseURL = oldBase }()

	tools := sciverseTools(sciverseSettings{Enabled: true, Token: "tok"})
	if len(tools) != 3 {
		t.Fatalf("tools = %d", len(tools))
	}
	if disabled := sciverseTools(sciverseSettings{Enabled: false, Token: "tok"}); len(disabled) != 0 {
		t.Fatalf("disabled tools = %d", len(disabled))
	}

	result, err := tools[0].Execute(context.Background(), map[string]any{
		"query":     "transformers",
		"top_k":     float64(3),
		"year_from": float64(2020),
		"lang":      "en",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Summary != "1 条证据" {
		t.Fatalf("summary = %q", result.Summary)
	}
	for _, want := range []string{`"title": "Paper"`, `"doc_id": "d1"`, `"venue": "Nature"`, `"page": 3`, `"year": 2024`} {
		if !strings.Contains(result.Text, want) {
			t.Errorf("result missing %s: %s", want, result.Text)
		}
	}
	if strings.Contains(result.Text, strings.Repeat("字", 1801)) {
		t.Error("chunk was not truncated to 1800 characters")
	}
	if strings.Contains(result.Text, `"F"`) {
		t.Error("authors should be limited to 5")
	}
	mu.Lock()
	body := searchBodies[len(searchBodies)-1]
	mu.Unlock()
	if body["top_k"] != float64(3) {
		t.Fatalf("top_k = %#v", body["top_k"])
	}
	filters := body["filters"].(map[string]any)
	if filters["lang"] != "en" {
		t.Fatalf("filters = %#v", filters)
	}
	if filters["publication_published_year"].(map[string]any)["gte"] != float64(2020) {
		t.Fatalf("year filter = %#v", filters)
	}

	readResult, err := tools[1].Execute(context.Background(), map[string]any{
		"doc_id": "d1",
		"offset": float64(200),
		"limit":  float64(1000),
	})
	if err != nil {
		t.Fatal(err)
	}
	if readResult.Summary != "5 字，还有后续" || !strings.Contains(readResult.Text, `"next_offset": 5`) {
		t.Fatalf("read result = %+v", readResult)
	}
	mu.Lock()
	query := contentQuery
	mu.Unlock()
	for _, want := range []string{"doc_id=d1", "offset=200", "limit=1000"} {
		if !strings.Contains(query, want) {
			t.Errorf("content query %q missing %q", query, want)
		}
	}

	relResult, err := tools[2].Execute(context.Background(), map[string]any{
		"unique_id": "paper:10.1/x",
		"relation":  "citations",
		"page":      float64(2),
		"page_size": float64(10),
	})
	if err != nil {
		t.Fatal(err)
	}
	if relResult.Summary != "2 条关系" || !strings.Contains(relResult.Text, `"title": "T2"`) {
		t.Fatalf("relations result = %+v", relResult)
	}
	mu.Lock()
	relBody := relationsBody
	mu.Unlock()
	if relBody["relation"] != "CITATIONS" || relBody["page"] != float64(2) || relBody["page_size"] != float64(10) {
		t.Fatalf("relations request = %#v", relBody)
	}

	// Argument validation.
	if _, err := tools[0].Execute(context.Background(), map[string]any{"query": " "}); err == nil || err.Error() != "query 不能为空" {
		t.Fatalf("query validation = %v", err)
	}
	if _, err := tools[1].Execute(context.Background(), map[string]any{"doc_id": ""}); err == nil || err.Error() != "doc_id 不能为空" {
		t.Fatalf("doc_id validation = %v", err)
	}
	if _, err := tools[2].Execute(context.Background(), map[string]any{"unique_id": "x", "relation": "BAD"}); err == nil {
		t.Fatal("expected relation validation error")
	}

	list, err := testSciverseAPI(context.Background(), "tok2")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0] != "连接成功，测试检索返回 1 条结果" {
		t.Fatalf("testSciverse = %v", list)
	}

	// HTTP errors become Go errors with Sciverse's message.
	if _, err := sciverseRequest(context.Background(), "/fail", http.MethodGet, nil, nil, "tok"); err == nil || err.Error() != "Sciverse 500：boom" {
		t.Fatalf("request error = %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	for _, auth := range auths {
		if !strings.HasPrefix(auth, "Bearer tok") {
			t.Fatalf("unexpected Authorization header: %q", auth)
		}
	}
}
