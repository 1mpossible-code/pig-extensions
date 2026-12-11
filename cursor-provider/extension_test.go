package cursor_provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

func TestDiscoveryAndCanonicalIDs(t *testing.T) {
	models := parseModels("Available\n auto - Auto (default)\nsonnet-4.6 - Claude (current)\nsonnet-4.6-thinking - Claude Thinking\nnew-high - New\n")
	out := providerModels(models)
	if len(out) != 3 || out[0]["id"] != "auto" || out[0]["name"] != "Auto (Cursor)" ||
		out[1]["id"] != "claude-sonnet-4-6" || out[2]["reasoning"] != true {
		t.Fatal(out)
	}
	if got := cliModel("claude-sonnet-4-6", "high"); got != "sonnet-4.6-thinking" {
		t.Fatal(got)
	}
}

func TestTranscriptKeepsContextAndOmitsImageData(t *testing.T) {
	got := transcript(map[string]any{"systemPrompt": "instructions", "messages": []any{
		map[string]any{"role": "user", "content": "first turn"},
		map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "previous answer"}}},
		map[string]any{"role": "toolResult", "toolName": "read", "content": []any{
			map[string]any{"type": "image", "data": "private-base64", "mimeType": "image/png"},
			map[string]any{"type": "text", "text": "read result"},
		}},
	}})
	for _, want := range []string{"[System]\ninstructions", "[User]\nfirst turn", "[Assistant]\nprevious answer", "[Tool result: read]", "image/png", "read result"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "private-base64") {
		t.Fatal("sent image data")
	}
}

func TestCursorPromptBudgetAndAskMode(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "agent")
	if err := os.WriteFile(bin, []byte(`#!/bin/sh
set -eu
[ "$#" -eq 14 ] && [ "$2 $3 $4 $5 ${13}" = '--mode ask --sandbox enabled --' ] || exit 2
printf '%s' "${14}" > received
printf '%s\n' '{"type":"result","subtype":"success","result":"ok"}'
`), 0700); err != nil {
		t.Fatal(err)
	}
	run := func(prompt string) map[string]any {
		s := &responseStream{stream: sdk.CreateAssistantMessageEventStream(), start: time.Now()}
		s.run(context.Background(), bin, dir, "auto", prompt)
		return s.stream.Result()
	}
	path := filepath.Join(dir, "received")
	prompt := strings.Repeat("é", cursorPromptLimit/2)
	if got := run(prompt + "!"); got["stopReason"] != "error" || !strings.Contains(str(got["errorMessage"]), "/compact") {
		t.Fatal(got)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("over-limit request must not start Cursor: %v", err)
	}
	result := run(prompt)
	got, err := os.ReadFile(path)
	if err != nil || string(got) != prompt || result["stopReason"] != "stop" {
		t.Fatalf("received %d of %d bytes: %v; result: %v", len(got), len(prompt), err, result)
	}
}

func TestCursorStreamingAndCancellation(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "agent")
	mk := func(body string) {
		t.Helper()
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	run := func(ctx context.Context) map[string]any {
		t.Helper()
		s := &responseStream{stream: sdk.CreateAssistantMessageEventStream(), start: time.Now()}
		s.run(ctx, bin, dir, "auto", "example")
		return s.stream.Result()
	}
	mk(`printf '%s\n' \
 '{"type":"assistant","timestamp_ms":1,"message":{"content":[{"type":"text","text":"red"}]}}' \
 '{"type":"assistant","timestamp_ms":2,"message":{"content":[{"type":"text","text":" green"}]}}' \
 '{"type":"assistant","message":{"content":[{"type":"text","text":"red green"}]}}' \
 '{"type":"result","subtype":"success","result":"red green"}'`)
	got := run(context.Background())
	if got["stopReason"] != "stop" || got["content"].([]map[string]any)[0]["text"] != "red green" {
		t.Fatal(got)
	}
	mk("exec sleep 30")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if got := run(ctx); got["stopReason"] != "aborted" || time.Since(start) > 3*time.Second {
		t.Fatal(got)
	}
	mk(`printf '%s\n' '{"type":"assistant","message":{"content":[{"type":"text","text":"partial"}]}}'; exit 2`)
	if got := run(context.Background()); got["stopReason"] != "error" {
		t.Fatal(got)
	}
	if !strings.Contains(failure(errors.New("failed"), "Workspace Trust Required"), "trusted this workspace") {
		t.Fatal("untrusted workspace error not actionable")
	}
}
