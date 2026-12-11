package auto_session_name

import (
	"strings"
	"sync"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

// Port of auto-session-name.ts: name the session from the first user message.

func Extension() *sdk.Extension {
	e := sdk.New("auto-session-name")
	var (
		mu    sync.Mutex
		named bool
	)

	e.OnEvent(sdk.EventSessionStart, func(ctx sdk.Context, _ map[string]any) (any, error) {
		name, err := ctx.GetSessionName()
		mu.Lock()
		named = err == nil && name != nil && strings.TrimSpace(*name) != ""
		mu.Unlock()
		return nil, nil
	})

	e.OnEvent(sdk.EventAgentEnd, func(ctx sdk.Context, data map[string]any) (any, error) {
		mu.Lock()
		already := named
		mu.Unlock()
		if already {
			return nil, nil
		}
		text := firstUserText(data)
		if text == "" {
			return nil, nil
		}
		name := strings.TrimSpace(strings.ReplaceAll(text, "\n", " "))
		if name == "" {
			return nil, nil
		}
		if len(name) > 60 {
			name = name[:60]
		}
		if err := ctx.SetSessionName(name); err != nil {
			return nil, nil
		}
		mu.Lock()
		named = true
		mu.Unlock()
		return nil, nil
	})

	return e
}

func firstUserText(data map[string]any) string {
	msgs, _ := data["messages"].([]any)
	for _, raw := range msgs {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		role, _ := m["role"].(string)
		if role != "user" {
			continue
		}
		switch c := m["content"].(type) {
		case string:
			return c
		case []any:
			var b strings.Builder
			for _, part := range c {
				pm, ok := part.(map[string]any)
				if !ok {
					continue
				}
				if t, _ := pm["type"].(string); t == "text" {
					if s, _ := pm["text"].(string); s != "" {
						if b.Len() > 0 {
							b.WriteByte(' ')
						}
						b.WriteString(s)
					}
				}
			}
			return b.String()
		}
	}
	return ""
}
