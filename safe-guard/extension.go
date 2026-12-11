package safe_guard

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

// Dangerous shell patterns (from the backed-up TypeScript safe-guard).
var dangerousPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\brm\s+(-[a-zA-Z]*f[a-zA-Z]*\s+|.*-rf\b|.*--force\b)`),
	regexp.MustCompile(`\bsudo\s+rm\b`),
	regexp.MustCompile(`(?i)\b(DROP|TRUNCATE|DELETE\s+FROM)\b`),
	regexp.MustCompile(`\bchmod\s+777\b`),
	regexp.MustCompile(`\bmkfs\b`),
	regexp.MustCompile(`\bdd\s+if=`),
	regexp.MustCompile(`>\s*/dev/sd[a-z]`),
}

// Protected path fragments for write/edit and shell write-like commands.
var protectedPaths = []string{
	".env",
	".git/",
	"node_modules/",
	".pi/",
	".pig/",
	"id_rsa",
	".ssh/",
}

var shellWriteCmds = []*regexp.Regexp{
	regexp.MustCompile(`(?:^|[\s;|&])(?:tee|cp|mv|install)\b`),
}

func hasRedirect(cmd string) bool {
	for i := 0; i < len(cmd); i++ {
		if cmd[i] != '>' {
			continue
		}
		// skip >> append
		if i+1 < len(cmd) && cmd[i+1] == '>' {
			i++
			continue
		}
		// skip digit-prefixed fd redirects like 2>
		if i > 0 && cmd[i-1] >= '0' && cmd[i-1] <= '9' {
			continue
		}
		return true
	}
	return false
}

func confirmed(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

func stringField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	default:
		return fmt.Sprint(t)
	}
}

func pathHit(path string) string {
	for _, hit := range protectedPaths {
		if strings.Contains(path, hit) {
			return hit
		}
	}
	return ""
}

func looksLikeShellWrite(cmd string) bool {
	if hasRedirect(cmd) {
		return true
	}
	for _, pat := range shellWriteCmds {
		if pat.MatchString(cmd) {
			return true
		}
	}
	return false
}

func protectedInCommand(cmd string) string {
	if hit := pathHit(cmd); hit != "" {
		return hit
	}
	fields := strings.FieldsFunc(cmd, func(r rune) bool {
		return strings.ContainsRune(" \t\n\r;|&<>()[]{}\"'`", r)
	})
	for _, f := range fields {
		base := filepath.Base(strings.Trim(f, `"'`))
		for _, hit := range protectedPaths {
			clean := strings.TrimSuffix(hit, "/")
			if base == clean || strings.Contains(f, hit) {
				return hit
			}
		}
	}
	return ""
}

func allowDangerous(ctx sdk.Context, cmd string) (any, error) {
	if !ctx.HasUI() {
		return map[string]any{
			"block":  true,
			"reason": "Dangerous command blocked (no UI for confirmation)",
		}, nil
	}
	ok, err := ctx.Confirm("Dangerous Command", fmt.Sprintf("Execute: %s?", cmd))
	if err != nil {
		return map[string]any{"block": true, "reason": "Blocked: confirmation failed"}, nil
	}
	if !confirmed(ok) {
		return map[string]any{"block": true, "reason": "Blocked by user"}, nil
	}
	return nil, nil
}

func allowProtected(ctx sdk.Context, path, hit string) (any, error) {
	if !ctx.HasUI() {
		return map[string]any{
			"block":  true,
			"reason": "Protected path: " + hit,
		}, nil
	}
	ok, err := ctx.Confirm("Protected Path", fmt.Sprintf("Allow write to %s?", path))
	if err != nil {
		return map[string]any{"block": true, "reason": "Protected path: " + hit}, nil
	}
	if !confirmed(ok) {
		return map[string]any{"block": true, "reason": "Protected path: " + hit}, nil
	}
	return nil, nil
}

func checkBashCommand(ctx sdk.Context, cmd string) (any, error) {
	for _, pat := range dangerousPatterns {
		if pat.MatchString(cmd) {
			return allowDangerous(ctx, cmd)
		}
	}
	if looksLikeShellWrite(cmd) {
		if hit := protectedInCommand(cmd); hit != "" {
			return allowProtected(ctx, cmd, hit)
		}
	}
	return nil, nil
}

func blockUserBash(reason string) map[string]any {
	return map[string]any{
		"result": map[string]any{
			"output":    reason,
			"exitCode":  1,
			"cancelled": false,
			"truncated": false,
		},
	}
}

func Extension() *sdk.Extension {
	e := sdk.New("safe-guard")

	e.OnEvent(sdk.EventToolCall, func(ctx sdk.Context, data map[string]any) (any, error) {
		toolName := stringField(data, "toolName")
		input, _ := data["input"].(map[string]any)

		switch toolName {
		case "bash":
			return checkBashCommand(ctx, stringField(input, "command"))
		case "write", "edit":
			path := stringField(input, "path")
			if hit := pathHit(path); hit != "" {
				return allowProtected(ctx, path, hit)
			}
		}
		return nil, nil
	})

	// ! / !! commands do not go through tool_call; gate them the same way.
	e.OnEvent(sdk.EventUserBash, func(ctx sdk.Context, data map[string]any) (any, error) {
		cmd := stringField(data, "command")
		res, err := checkBashCommand(ctx, cmd)
		if err != nil {
			return nil, err
		}
		if res == nil {
			return nil, nil
		}
		m, _ := res.(map[string]any)
		reason, _ := m["reason"].(string)
		if reason == "" {
			reason = "Blocked by safe-guard"
		}
		return blockUserBash(reason), nil
	})

	return e
}
