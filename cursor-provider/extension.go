package cursor_provider

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

// Embedded model metadata and canonical aliases from the previous MIT-licensed provider.
// The CLI, not this list, determines what is available whenever discovery succeeds.
//
//go:embed models.json
var modelData []byte

type modelDef struct {
	ID, Name                 string
	Reasoning                bool
	ContextWindow, MaxTokens int
}

var catalog struct {
	Models  []modelDef
	Aliases map[string]map[string]string
}

func init() {
	if err := json.Unmarshal(modelData, &catalog); err != nil {
		panic(err)
	}
}

func Extension() *sdk.Extension {
	e := sdk.New("cursor-provider")
	bin := cursorBinary()
	e.RegisterProvider("cursor", providerConfig(bin, cachedModels()))
	e.Command("cursor-models", "Refresh available models using `cursor-agent models`", func(ctx sdk.Context, _ string) error {
		models, err := discover(requestContext{ctx}, bin)
		if err != nil {
			return err
		}
		if err := ctx.ModelRegistry().RegisterProvider("cursor", providerConfig(bin, models)); err != nil {
			return fmt.Errorf("refresh Cursor models: %w", err)
		}
		if err := saveModels(models); err != nil {
			return fmt.Errorf("Cursor models refreshed for this session only: %w", err)
		}
		ctx.Notify(fmt.Sprintf("Refreshed %d Cursor models.", len(providerModels(models))), "info")
		return nil
	})
	e.Command("cursor-login", "Show how to log in through the official Cursor CLI", func(ctx sdk.Context, _ string) error {
		// The Go runner's stdio belongs to PiG's protocol, not the terminal.
		ctx.Notify("Run `cursor-agent login` in a shell, then use /cursor-status.", "info")
		return nil
	})
	e.Command("cursor-status", "Check Cursor CLI authentication", func(ctx sdk.Context, _ string) error {
		c, cancel := context.WithTimeout(requestContext{ctx}, 15*time.Second)
		defer cancel()
		out, err := command(c, bin, "status", "--format", "json").Output()
		var status struct{ IsAuthenticated bool }
		if err != nil || json.Unmarshal(out, &status) != nil || !status.IsAuthenticated {
			ctx.Notify("Cursor authentication not ready. Check `cursor-agent status` in a shell.", "warning")
		} else {
			ctx.Notify("Cursor CLI authentication is ready.", "info")
		}
		return nil
	})
	e.Command("cursor-logout", "Log out through the official Cursor CLI", func(ctx sdk.Context, _ string) error {
		c, cancel := context.WithTimeout(requestContext{ctx}, 15*time.Second)
		defer cancel()
		if err := command(c, bin, "logout").Run(); err != nil {
			return fmt.Errorf("Cursor logout failed; run `cursor-agent logout` in a shell: %w", err)
		}
		ctx.Notify("Logged out of Cursor CLI.", "info")
		return nil
	})
	return e
}

func providerConfig(bin string, models []modelDef) sdk.ProviderConfig {
	return sdk.ProviderConfig{
		"baseUrl": "cli://cursor-agent",
		"api":     "cursor-cli",
		// Non-secret registration marker. The subprocess owns authentication.
		"apiKey":       "cursor-cli",
		"models":       providerModels(models),
		"streamSimple": streamCursor(bin),
	}
}

func cursorBinary() string {
	for _, key := range []string{"CURSOR_AGENT_PATH", "AGENT_PATH"} {
		if path := os.Getenv(key); path != "" {
			return path
		}
	}
	if path, err := exec.LookPath("cursor-agent"); err == nil {
		return path
	}
	return "agent"
}

// The SDK's request Done/Err also carry provider stream aborts, including when
// no normal agent turn is active (a direct provider request).
type requestContext struct{ sdk.Context }

func (requestContext) Deadline() (time.Time, bool) { return time.Time{}, false }
func (requestContext) Value(any) any               { return nil }

// The Cursor CLI is a launcher and can spawn children. Cancel the invocation's
// process group, not just its first PID. No shell is used to interpolate input.
func command(ctx context.Context, bin string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		} else {
			return err
		}
	}
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

var modelLine = regexp.MustCompile(`^([\w][\w.-]*)\s+-\s+(.+?)(?:\s+\((?:current|default|current,\s*default)\))?$`)

func discover(parent context.Context, bin string) ([]modelDef, error) {
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	out, err := command(ctx, bin, "models").Output()
	if err != nil {
		return nil, fmt.Errorf("Cursor model discovery failed (%w); check `cursor-agent status`", err)
	}
	models := parseModels(string(out))
	if len(models) == 0 {
		return nil, errors.New("Cursor CLI returned no models; previous catalog kept")
	}
	return models, nil
}

func modelCache() string {
	dir := os.Getenv("PIG_CODING_AGENT_DIR")
	if dir == "" {
		root := os.Getenv("PIG_HOME")
		if root == "" {
			home, _ := os.UserHomeDir()
			root = filepath.Join(home, ".pig")
		}
		dir = filepath.Join(root, "agent")
	}
	return filepath.Join(dir, "cursor-model-cache.json")
}

func cachedModels() []modelDef {
	if data, err := os.ReadFile(modelCache()); err == nil {
		var models []modelDef
		if json.Unmarshal(data, &models) == nil && len(models) > 0 {
			return models
		}
	}
	return catalog.Models
}

func saveModels(models []modelDef) error {
	path := modelCache()
	tmp, err := os.CreateTemp(filepath.Dir(path), ".cursor-models-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = json.NewEncoder(tmp).Encode(models)
	closeErr := tmp.Close()
	if err = errors.Join(err, closeErr); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func parseModels(output string) []modelDef {
	known := map[string]modelDef{}
	for _, model := range catalog.Models {
		known[model.ID] = model
	}
	var result []modelDef
	for _, line := range strings.Split(output, "\n") {
		match := modelLine.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}
		id := match[1]
		def, ok := known[id]
		if !ok {
			def = modelDef{ID: id, ContextWindow: 200000, MaxTokens: 32768,
				Reasoning: strings.HasSuffix(id, "-thinking") || strings.HasSuffix(id, "-high") || strings.HasSuffix(id, "-xhigh")}
		}
		def.Name = match[2]
		result = append(result, def)
	}
	return result
}

func providerModels(models []modelDef) []map[string]any {
	var out []map[string]any
	canonical, seen := map[string]string{}, map[string]bool{}
	available := map[string]bool{}
	for _, m := range models {
		available[m.ID] = true
	}
	for id, family := range catalog.Aliases {
		if cli := family["default"]; available[cli] {
			canonical[cli] = id
		}
	}
	// Hide old variants only when their canonical default is still listed.
	for id, family := range catalog.Aliases {
		if !available[family["default"]] {
			continue
		}
		for level, cli := range family {
			if level != "default" && canonical[cli] == "" {
				canonical[cli] = id
			}
		}
	}
	for _, m := range models {
		id := canonical[m.ID]
		if id == "" {
			id = m.ID
		}
		if cli := catalog.Aliases[id]["default"]; cli != "" && available[cli] && m.ID != cli {
			continue
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, map[string]any{"id": id, "name": m.Name + " (Cursor)", "reasoning": m.Reasoning || len(catalog.Aliases[id]) > 1,
			"input": []string{"text"}, "cost": map[string]int{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0},
			"contextWindow": m.ContextWindow, "maxTokens": m.MaxTokens})
	}
	return out
}

func cliModel(id, reasoning string) string {
	if family := catalog.Aliases[id]; family != nil {
		if variant := family[reasoning]; variant != "" {
			return variant
		}
		return family["default"]
	}
	return id
}

func str(value any) string {
	s, _ := value.(string)
	return s
}

func transcript(request map[string]any) string {
	var sections []string
	if system := str(request["systemPrompt"]); system != "" {
		sections = append(sections, "[System]\n"+system)
	}
	messages, _ := request["messages"].([]any)
	for _, raw := range messages {
		m, _ := raw.(map[string]any)
		role := str(m["role"])
		var label string
		switch role {
		case "user":
			label = "User"
		case "assistant":
			label = "Assistant"
		case "toolResult":
			label = "Tool result: " + str(m["toolName"])
		default:
			continue
		}
		var parts []string
		switch content := m["content"].(type) {
		case string:
			parts = append(parts, content)
		case []any:
			for _, rawBlock := range content {
				block, _ := rawBlock.(map[string]any)
				switch str(block["type"]) {
				case "text":
					parts = append(parts, str(block["text"]))
				case "image":
					if role != "assistant" {
						parts = append(parts, fmt.Sprintf("[Image: %s, ~%d bytes; image not sent]", str(block["mimeType"]), len(str(block["data"]))*3/4))
					}
				}
			}
		}
		if text := strings.Join(parts, "\n"); strings.TrimSpace(text) != "" {
			sections = append(sections, "["+label+"]\n"+text)
		}
	}
	return strings.Join(sections, "\n\n")
}

type cursorEvent struct {
	Type, Subtype string
	Timestamp     *int64 `json:"timestamp_ms"`
	IsError       bool   `json:"is_error"`
	Result        string
	Message       struct{ Content []struct{ Type, Text string } }
	ToolCall      map[string]json.RawMessage `json:"tool_call"`
	Usage         struct{ InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens int }
}

type responseStream struct {
	stream *sdk.ModelEventStream
	model  map[string]any
	start  time.Time
	ttft   int64
	text   strings.Builder
	part   strings.Builder
	result cursorEvent
}

func (s *responseStream) message(stop string) map[string]any {
	blocks := []map[string]any{}
	if s.text.Len() > 0 {
		blocks = append(blocks, map[string]any{"type": "text", "text": s.text.String()})
	}
	u := s.result.Usage
	m := map[string]any{"role": "assistant", "provider": "cursor", "api": "cursor-cli",
		"model": s.model["id"], "timestamp": s.start.UnixMilli(), "content": blocks, "stopReason": stop,
		"usage": map[string]any{"input": max(0, u.InputTokens-u.CacheReadTokens), "output": u.OutputTokens,
			"cacheRead": u.CacheReadTokens, "cacheWrite": u.CacheWriteTokens, "totalTokens": u.InputTokens + u.OutputTokens,
			"cost": map[string]int{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0, "total": 0}}}
	if s.ttft > 0 {
		m["ttftMs"] = s.ttft
	}
	return m
}

func (s *responseStream) append(delta string) {
	if delta == "" {
		return
	}
	if s.text.Len() == 0 {
		s.ttft = time.Since(s.start).Milliseconds()
		partial := s.message("stop")
		partial["content"] = []map[string]any{{"type": "text", "text": ""}}
		s.stream.Push(map[string]any{"type": "text_start", "contentIndex": 0, "partial": partial})
	}
	s.text.WriteString(delta)
	s.stream.Push(map[string]any{"type": "text_delta", "contentIndex": 0, "delta": delta, "partial": s.message("stop")})
}

func (s *responseStream) event(event cursorEvent) {
	switch event.Type {
	case "assistant":
		var text strings.Builder
		for _, b := range event.Message.Content {
			if b.Type == "text" {
				text.WriteString(b.Text)
			}
		}
		if event.Timestamp != nil {
			s.part.WriteString(text.String())
			s.append(text.String())
			return
		}
		// Recent CLIs emit timestamped fragments, then a complete snapshot.
		// Older versions may emit only the snapshot.
		if current := s.part.String(); strings.HasPrefix(text.String(), current) {
			s.append(strings.TrimPrefix(text.String(), current))
		}
		s.part.Reset()
	case "tool_call":
		if event.Subtype == "started" {
			for name := range event.ToolCall {
				s.append("\n[Cursor " + strings.TrimSuffix(name, "ToolCall") + "]\n")
			}
		}
	case "result", "error":
		s.result = event
	}
}

func streamCursor(bin string) sdk.ProviderStreamSimpleFunc {
	return func(ctx sdk.Context, model, request, options map[string]any) (*sdk.ModelEventStream, error) {
		s := &responseStream{stream: sdk.CreateAssistantMessageEventStream(), model: model, start: time.Now()}
		go s.run(requestContext{ctx}, bin, ctx.Cwd(), cliModel(str(model["id"]), str(options["reasoning"])), transcript(request))
		return s.stream, nil
	}
}

// shortcut: keep below Linux's 128 KiB per-argument ceiling until Cursor
// documents a headless stdin or prompt-file interface.
const cursorPromptLimit = 112 * 1024

func (s *responseStream) run(ctx context.Context, bin, dir, model, prompt string) {
	s.stream.Push(map[string]any{"type": "start", "partial": s.message("stop")})
	if len(prompt) > cursorPromptLimit {
		s.finish("error", fmt.Sprintf("Cursor context is %d bytes; the CLI prompt limit is %d. Run /compact and retry, or switch providers. No context was sent or dropped.", len(prompt), cursorPromptLimit))
		return
	}
	cmd := command(ctx, bin, "--print", "--mode", "ask", "--sandbox", "enabled", "--output-format", "stream-json",
		"--stream-partial-output", "--model", model, "--workspace", dir, "--", prompt)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err == nil {
		scanner := bufio.NewScanner(out)
		scanner.Buffer(make([]byte, 4096), 8<<20)
		for scanner.Scan() {
			var event cursorEvent
			if json.Unmarshal(scanner.Bytes(), &event) == nil {
				s.event(event)
			}
		}
		err = scanner.Err()
		if err != nil {
			_ = cmd.Cancel()
		}
		waitErr := cmd.Wait()
		if err == nil {
			err = waitErr
		}
	}
	if ctx.Err() != nil {
		s.finish("aborted", "")
		return
	}
	if err != nil || s.result.Type != "result" || s.result.IsError || s.result.Subtype != "success" {
		s.finish("error", failure(err, stderr.String()+" "+s.result.Result))
		return
	}
	if s.text.Len() == 0 {
		s.append(s.result.Result)
	}
	s.finish("stop", "")
}

func (s *responseStream) finish(stop, detail string) {
	m := s.message(stop)
	if s.text.Len() > 0 {
		s.stream.Push(map[string]any{"type": "text_end", "contentIndex": 0, "content": s.text.String(), "partial": m})
	}
	if stop == "stop" {
		s.stream.Push(map[string]any{"type": "done", "reason": stop, "message": m})
	} else {
		if detail != "" {
			m["errorMessage"] = detail
		}
		s.stream.Push(map[string]any{"type": "error", "reason": stop, "error": m})
	}
}

func failure(err error, details string) string {
	details = strings.ToLower(details)
	var exit *exec.ExitError
	switch {
	case errors.Is(err, syscall.E2BIG):
		return "Cursor CLI exceeded the OS limit for arguments and environment. Run /compact or reduce the shell environment and retry, or switch providers."
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, os.ErrNotExist):
		return "Cursor CLI not found; install `cursor-agent` or set CURSOR_AGENT_PATH."
	case strings.Contains(details, "workspace trust"):
		return "Cursor CLI has not trusted this workspace. Review it in `cursor-agent` before retrying."
	case strings.Contains(details, "login"), strings.Contains(details, "unauthorized"), strings.Contains(details, "authentication"):
		return "Cursor CLI authentication failed; check `cursor-agent status` or run `cursor-agent login`."
	case strings.Contains(details, "rate limit"), strings.Contains(details, "quota"):
		return "Cursor CLI reported a rate or subscription limit."
	case strings.Contains(details, "model") && (strings.Contains(details, "invalid") || strings.Contains(details, "unknown")):
		return "Cursor CLI rejected the model; check `cursor-agent models`."
	case errors.As(err, &exit):
		return "Cursor CLI exited with code " + strconv.Itoa(exit.ExitCode()) + "; check `cursor-agent status` and workspace trust."
	default:
		return "Cursor CLI did not return a successful result."
	}
}
