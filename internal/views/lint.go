package views

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

const maxWarnings = 8

// needsUI finds the taps of a drawn widget whose function wants params a tap cannot give: words, a picture or a choice
// the owner has to make first. Such a tap belongs on a page, opened with openPage, or on a button with fields.
func needsUI(sk skills.Skill, rows []db.RenderedView) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range rows {
		var w widgetdef.WidgetDefinition
		if r.Tree == "" || widgetdef.Decode(json.RawMessage(r.Tree), &w) != nil {
			continue
		}
		for _, t := range widgetdef.Taps(w) {
			slug, name, ok := strings.Cut(t.Action, "#")
			if !ok || slug != sk.Slug || seen[t.Action] {
				continue
			}
			i := slices.IndexFunc(sk.Functions, func(f skills.Function) bool { return f.Name == name })
			if i < 0 {
				continue
			}
			missing := slices.DeleteFunc(required(sk.Functions[i].Params), func(k string) bool { return slices.Contains(t.Gives(), k) })
			if len(missing) == 0 {
				continue
			}
			seen[t.Action] = true
			out = append(out, fmt.Sprintf("%s needs %s, which a tap on the widget cannot give; open a page with openPage for it, or give the button fields", name, strings.Join(missing, ", ")))
			if len(out) == maxWarnings {
				return out
			}
		}
	}
	return out
}

func required(schema json.RawMessage) []string {
	var s struct {
		Required []string `json:"required"`
	}
	if len(schema) == 0 || json.Unmarshal(schema, &s) != nil {
		return nil
	}
	return s.Required
}
