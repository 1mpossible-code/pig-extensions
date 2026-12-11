package websearch

import (
	"errors"
	"strings"
	"testing"
)

func TestCodexSearchUsesStructuredSources(t *testing.T) {
	stream := `not JSON
{"type":"future.event","item":{"type":"web_search","results":[{"url":"https://go.dev/ignore"}]}}
{"type":"error","message":"temporary interruption"}
{"type":"item.completed","item":{"type":"agent_message","text":"old preamble"}}
{"type":"item.completed","item":{"type":"web_search","results":[
  {"title":"unwanted","url":"https://other.example/"},
  {"title":"invalid","url":"file:///data"},
  {"title":"Go","url":"https://go.dev/","snippet":"The Go Programming Language"},
  {"title":"duplicate","url":"https://go.dev/"},
  {"title":"Docs","url":"https://go.dev/doc/"}
]}}
{"type":"item.completed","item":{"type":"agent_message","text":"Summary"}}
{"type":"turn.completed"}`
	stream = strings.ReplaceAll(stream, "\n  ", " ")
	stream = strings.ReplaceAll(stream, "\n]}}", "]}}")
	limit := 1.0
	got, err := readCodexSearch(strings.NewReader(stream), SearchOptions{NumResults: &limit, DomainFilter: []string{"go.dev"}})
	if err != nil || len(got.Results) != 1 || got.Results[0].URL != "https://go.dev/" || got.Answer != "Summary" {
		t.Fatalf("%#v, %v", got, err)
	}
}

func TestCodexSearchRejectsBadStreams(t *testing.T) {
	for _, tc := range []struct{ name, stream, want string }{
		{"malformed", `{"type":`, "malformed JSONL"},
		{"unknown event", `{"type":"future.event"}`, "no matching"},
		{"missing sources", `{"type":"item.completed","item":{"type":"agent_message","text":"https://go.dev/"}}`, "no matching"},
		{"failed after partial results", `{"type":"item.completed","item":{"type":"web_search","results":[{"url":"https://go.dev/"}]}}
{"type":"turn.failed","error":{"message":"private diagnostic"}}`, "reported a web search failure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := readCodexSearch(strings.NewReader(tc.stream), SearchOptions{})
			if got != nil || err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private diagnostic") {
				t.Fatalf("%#v, %v", got, err)
			}
		})
	}
}

func TestCodexSearchReportsQuota(t *testing.T) {
	for _, stream := range []string{
		`{"type":"turn.failed","error":{"message":"You have hit your usage limit"}}`,
		`{"type":"error","code":"insufficient_quota","message":"private diagnostic"}
{"type":"turn.failed","error":{"message":"connection closed"}}`,
		`{"type":"error","message":"rate limit exceeded"}`,
	} {
		got, err := readCodexSearch(strings.NewReader(stream), SearchOptions{})
		if got != nil || !errors.Is(err, errCodexQuota) {
			t.Fatalf("%#v, %v", got, err)
		}
	}
}
