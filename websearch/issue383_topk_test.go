package websearch

// 回归测试（tools#383）：Searxng.Search 的预分配不得随调用方 topK 无界放大
// （rag#138 同款）：返回切片容量应受实际上游候选数约束，而不是 topK 原值。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func issue383Server(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestSearchDoesNotPreallocateByHugeTopK_Issue383 上游只有 1 条结果时，
// topK=1_000_000 不得让返回切片预分配出 1e6 容量（旧代码 cap=1000000）。
func TestSearchDoesNotPreallocateByHugeTopK_Issue383(t *testing.T) {
	srv := issue383Server(t, "{\"results\":[{\"title\":\"t\",\"url\":\"https://example.com\",\"content\":\"c\"}]}")
	s := NewSearxng(srv.URL, 0)
	res, err := s.Search(context.Background(), "q", 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 {
		t.Fatalf("应返回 1 条结果，实得 %d", len(res))
	}
	if cap(res) > 1 {
		t.Fatalf("预分配容量应受候选数约束（≤1），实得 cap=%d——按调用方 topK 预分配会引爆内存", cap(res))
	}
}

// TestSearchTopKTruncatesCandidates_Issue383 对照：topK=2、上游 3 条候选时
// 结果截断为 2 条，容量也不超过实际需要的 2。
func TestSearchTopKTruncatesCandidates_Issue383(t *testing.T) {
	srv := issue383Server(t, "{\"results\":[{\"title\":\"a\",\"url\":\"https://a.example\"},{\"title\":\"b\",\"url\":\"https://b.example\"},{\"title\":\"c\",\"url\":\"https://c.example\"}]}")
	s := NewSearxng(srv.URL, 0)
	res, err := s.Search(context.Background(), "q", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 {
		t.Fatalf("topK=2 应返回 2 条，实得 %d", len(res))
	}
	if cap(res) > 2 {
		t.Fatalf("容量不应超过 topK=2，实得 cap=%d", cap(res))
	}
}

// TestSearchNonPositiveTopKFallback_Issue383 对照：topK<=0 维持兜底 5 语义。
func TestSearchNonPositiveTopKFallback_Issue383(t *testing.T) {
	srv := issue383Server(t, "{\"results\":[{\"title\":\"a\",\"url\":\"https://a.example\"},{\"title\":\"b\",\"url\":\"https://b.example\"},{\"title\":\"c\",\"url\":\"https://c.example\"},{\"title\":\"d\",\"url\":\"https://d.example\"},{\"title\":\"e\",\"url\":\"https://e.example\"},{\"title\":\"f\",\"url\":\"https://f.example\"}]}")
	s := NewSearxng(srv.URL, 0)
	res, err := s.Search(context.Background(), "q", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 5 {
		t.Fatalf("topK<=0 应兜底 5 条，实得 %d", len(res))
	}
}
