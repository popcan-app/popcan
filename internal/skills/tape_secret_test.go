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

func TestTapeKeepsNoBodyOrCredentialOfARequest(t *testing.T) {
	t.Parallel()
	for _, via := range []string{"server", "browser"} {
		got := string(maskArgs("http.fetch", []any{"https://shop.example/", map[string]any{
			"via": via, "method": "POST", "body": "card=4111", "headers": map[string]any{"authorization": "Bearer abc", "X-CSRF-Token": "abc"},
			"Body": "4111", "Headers": map[string]any{"Authorization": "abc"},
		}}, nil))
		if strings.Contains(got, "4111") || strings.Contains(got, "abc") || !strings.Contains(got, via) {
			t.Errorf("%s: %s", via, got)
		}
	}
}

func TestTapeKeepsNoTypedText(t *testing.T) {
	t.Parallel()
	act := map[string]any{"kind": "setText", "text": "471 902"}
	for _, tc := range []struct {
		name string
		args []any
	}{
		{"devices.text", []any{0.0, "471 902"}},
		{"devices.text", []any{"471 902"}},
		{"devices.text", []any{"471 902", 0.0}},
		{"devices.text", []any{"x", 0.0, "471 902"}},
		{"devices.paste", []any{0.0, "471 902"}},
		{"devices.paste", []any{"471 902"}},
		{"devices.act", []any{0.0, map[string]any{"id": "a"}, act}},
		{"devices.act", []any{0.0, act}},
		{"devices.act", []any{act}},
	} {
		if got := string(maskArgs(tc.name, tc.args, nil)); strings.Contains(got, "471 902") || !strings.Contains(got, "sha256") {
			t.Errorf("%s: %s", tc.name, got)
		}
	}
	if got := string(maskArgs("devices.act", []any{0.0, map[string]any{"text": "Name"}, act}, nil)); !strings.Contains(got, "Name") {
		t.Errorf("the node that was looked for is not named: %s", got)
	}
}
