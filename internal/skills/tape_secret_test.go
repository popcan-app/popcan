package skills

import (
	"strings"
	"testing"
)

func TestTapeKeepsNoRevealSecret(t *testing.T) {
	t.Parallel()
	blocks := func(text string) []any {
		return []any{
			map[string]any{"type": "reveal", "label": "Door", "button": "Show", "secret": map[string]any{"text": text}},
			map[string]any{"type": "reveal", "label": "Ticket", "button": "Show", "secret": map[string]any{"code": map[string]any{"format": "qr", "value": "TICKET-99", "label": "x"}}},
		}
	}
	for name, args := range map[string]func(string) []any{
		"widgets.define": func(s string) []any { return []any{"w", map[string]any{"title": "Parcel", "blocks": blocks(s)}} },
		"widgets.update": func(s string) []any { return []any{"w", blocks(s)} },
	} {
		call := args("471 902")
		got := string(maskArgs(name, call, nil))
		if strings.Contains(got, "471 902") || strings.Contains(got, "TICKET-99") || !strings.Contains(got, "Door") {
			t.Errorf("%s: %s", name, got)
		}
		if got == string(maskArgs(name, args("471 903"), nil)) {
			t.Errorf("%s: a replay would not see another secret", name)
		}
		if !strings.Contains(string(maskArgs("devices.tap", call, nil)), "471 902") {
			t.Errorf("%s: masking changed the arguments of the call itself", name)
		}
	}
}
