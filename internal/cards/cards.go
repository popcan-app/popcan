package cards

import (
	"embed"
	"slices"
)

const (
	WidgetPreview = "widget-preview"
	SignIn        = "sign-in"
	Ask           = "ask"
	Run           = "run"
	Wallet        = "wallet"
	SkillDiff     = "skill-diff"
	Code          = "code"
	Diff          = "diff"
	Repair        = "repair"
	Widget        = "widget"
	Page          = "page"
	Variants      = "variants"
)

var names = []string{WidgetPreview, SignIn, Ask, Run, Wallet, SkillDiff, Code, Diff, Repair, Widget, Page, Variants}

const notBuilt = `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Popcan</title></head><body><p>This card is not built. Run <code>make web</code>.</p></body></html>`

//go:embed all:static
var static embed.FS

// HTML is the self-contained page of one card; ok is false for a name that is not a card.
func HTML(name string) (html string, ok bool) {
	if !slices.Contains(names, name) {
		return "", false
	}
	b, err := static.ReadFile("static/" + name + ".html")
	if err != nil {
		return notBuilt, true
	}
	return string(b), true
}
