package views

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

const maxAdvice = 8

// ViewAdvice is a tap of a drawn widget whose function wants params a tap cannot give.
type ViewAdvice struct {
	Function string   `json:"function" doc:"The function of the skill the tap runs"`
	Needs    []string `json:"needs" doc:"The params it requires that the tap cannot give"`
}

// needsUI finds the taps of a drawn widget whose function wants params a tap cannot give: words, a picture or a choice
// the owner has to make first. Such a tap belongs on a page, opened by a link, or on a button with fields.
func needsUI(sk skills.Skill, rows []db.RenderedView) []ViewAdvice {
	var out []ViewAdvice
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
			needs := skills.TapNeeds(sk.Functions[i], t)
			if len(needs) == 0 {
				continue
			}
			seen[t.Action] = true
			out = append(out, ViewAdvice{Function: name, Needs: needs})
			if len(out) == maxAdvice {
				return out
			}
		}
	}
	return out
}
