package pagedef

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/widgetdef"
)

var (
	marks = strings.NewReplacer(`\`, "", "*", "", "_", "", "~", "", "`", "")
	// silent are the members of a widget that nobody reads on it.
	silent = []string{"type", "kind", "id", "action", "icon", "image", "src", "scene", "accent"}
)

// asksNoSecret reads all the words a typed field stands among, before and after it: a page could ask there instead of on
// the field itself. Other tabs are not seen with it, and the items of a grid are data.
func asksNoSecret(path string, bs []PageBlock, above []string) error {
	var typed bool
	own := slices.Clone(above)
	for _, b := range bs {
		typed = typed || slices.ContainsFunc(b.Fields, isTyped)
		if b.Widget != nil {
			typed = typed || slices.ContainsFunc(widgetdef.Taps(*b.Widget), func(t widgetdef.Tap) bool { return slices.ContainsFunc(t.Fields, isTyped) })
		}
		own = append(own, said(b)...)
	}
	all := slices.Clone(own)
	for i, b := range bs {
		for j, t := range b.Tabs {
			if err := asksNoSecret(fmt.Sprintf("%s.%d.tabs.%d.blocks", path, i, j), t.Blocks, append(slices.Clone(own), t.Label)); err != nil {
				return err
			}
			all = append(all, t.Label)
			walk(t.Blocks, func(b *PageBlock) { all = append(all, said(*b)...) })
		}
	}
	if typed && slices.ContainsFunc(all, func(s string) bool { return widgetdef.AsksForSecret(s) || widgetdef.AsksForSecret(marks.Replace(s)) }) {
		return bad(path, "a page never asks for a password, a PIN, a card number or a one-time code; leave the sign-in to the owner in the app")
	}
	return nil
}

func isTyped(f widgetdef.Field) bool { return f.Kind == "text" || f.Kind == "number" }

func said(b PageBlock) []string {
	out := []string{b.Text, b.Alt, b.Caption, b.Label, b.Title, b.Empty}
	if b.Widget == nil {
		return out
	}
	raw, err := json.Marshal(b.Widget)
	var v any
	if err != nil || json.Unmarshal(raw, &v) != nil {
		return out
	}
	return append(out, texts(v)...)
}

func texts(v any) []string {
	var out []string
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		for _, e := range x {
			out = append(out, texts(e)...)
		}
	case map[string]any:
		for k, e := range x {
			if !slices.Contains(silent, k) {
				out = append(out, texts(e)...)
			}
		}
	}
	return out
}
