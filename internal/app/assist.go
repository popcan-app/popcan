package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/api/devicesapi"
	"github.com/popcan-app/popcan/internal/assist"
	"github.com/popcan-app/popcan/internal/codes"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fixes"
	"github.com/popcan-app/popcan/internal/mirror"
	"github.com/popcan-app/popcan/internal/webcontent"
)

const targetWait = 10 * time.Second

// lateRepair is the mirror's repair before the models are wired: the device API is registered first.
type lateRepair struct{ a *App }

func (r lateRepair) f() *fixes.Service { return r.a.fixes }

func (r lateRepair) Of(ctx context.Context, pkg string) ([]fixes.Fix, error) {
	if f := r.f(); f != nil {
		return f.Of(ctx, pkg)
	}
	return nil, nil
}

func (r lateRepair) Guesses(ctx context.Context, pkg string, version int64) map[string]string {
	if f := r.f(); f != nil {
		return f.Guesses(ctx, pkg, version)
	}
	return nil
}

func (r lateRepair) Guess(ctx context.Context, g fixes.GuessRequest) {
	if f := r.f(); f != nil {
		f.Guess(ctx, g)
	}
}

func (r lateRepair) Recognize(ctx context.Context, pic []byte, w, h int) ([]mirror.Node, error) {
	if f := r.f(); f != nil {
		return f.Recognize(ctx, pic, w, h)
	}
	return nil, fixes.ErrUnset
}

func (r lateRepair) Guessing(ctx context.Context) bool {
	return r.f() != nil && r.a.Settings.Bool(ctx, "a11y.guessLabels")
}

func (r lateRepair) Recognizing(ctx context.Context) bool {
	return r.f() != nil && r.a.Settings.Bool(ctx, "a11y.recognize")
}

func (a *App) repairOptions(o *devicesapi.Options) {
	o.Repair = lateRepair{a}
	o.Voice = lateVoice{a}
	o.Reader = func(ctx context.Context, display int) (devicesapi.ReaderPage, error) {
		w := webcontent.New(a.Fleet)
		pages, err := w.Pages(ctx, &display)
		if err != nil {
			return devicesapi.ReaderPage{}, err
		}
		page, ok := ReaderPick(pages)
		if !ok {
			return devicesapi.ReaderPage{}, agenttools.ErrNotFound
		}
		if slices.Contains(a.keptApps(ctx), page.Package) {
			return devicesapi.ReaderPage{}, devicesapi.ErrReaderExcluded
		}
		p, err := w.Page(ctx, display, agenttools.PageOptions{Page: page.ID, Format: "markdown", MaxBytes: 256 << 10})
		if err != nil {
			return devicesapi.ReaderPage{}, err
		}
		f, err := w.Page(ctx, display, agenttools.PageOptions{Page: p.ID, Format: "forms"})
		if err != nil {
			f = agenttools.Page{}
		}
		return devicesapi.ReaderOf(p, f.Forms), nil
	}
	o.Code = func(ctx context.Context) (string, string, bool) {
		if a.Surfaces.Codes == nil {
			return "", "", false
		}
		l, err := a.Surfaces.Codes.List(ctx, codes.Access{Allowed: true})
		if err != nil || len(l.Items) == 0 {
			return "", "", false
		}
		c := l.Items[0]
		return c.Code, c.Sender, true
	}
}

// ReaderPick is the page the Reader reads: the visible one, or the first.
func ReaderPick(pages []agenttools.WebPage) (agenttools.WebPage, bool) {
	for _, p := range pages {
		if p.Visible {
			return p, true
		}
	}
	if len(pages) == 0 {
		return agenttools.WebPage{}, false
	}
	return pages[0], true
}

// wireA11y gives the accessibility features their models: the owner's fixes, guessed labels and recognised screens
// through the role vision, and spoken requests through the role fast.
func (a *App) wireA11y(ctx context.Context) {
	ag := &a.Agents
	a.fixes = fixes.New(fixes.Deps{Store: a.Store, AI: ag.Models, Roles: ag.Models, Settings: a.Settings, Log: a.Log})
	fixes.Register(a.API, a.fixes)
	as := assist.New(assist.Deps{AI: ag.Models, Settings: a.Settings, Store: a.Store, Log: a.Log, Apps: func(ctx context.Context) ([]assist.App, error) {
		var out []assist.App
		err := a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
			apps, err := c.Apps(ctx, false)
			for _, x := range apps {
				out = append(out, assist.App{Package: x.Package, Label: x.Label})
			}
			return err
		})
		return out, err
	}})
	assist.Register(a.API, as)
}

// assistTarget names what a tap of an assist chat lands on and its app, from the screen as it stands: the text of the
// smallest element under the point, or of the element an act's selector finds. False when the screen cannot be read.
func (a *App) assistTarget(ctx context.Context, tool string, args json.RawMessage) (string, string, bool) {
	var in struct {
		Display *int `json:"display"`
		X       int  `json:"x"`
		Y       int  `json:"y"`
		X1      *int `json:"x1"`
		Y1      *int `json:"y1"`

		Selector agenttools.Selector `json:"selector"`
	}
	if json.Unmarshal(args, &in) != nil || a.Fleet == nil {
		return "", "", false
	}
	if in.X1 != nil && in.Y1 != nil {
		in.X, in.Y = *in.X1, *in.Y1
	}
	display := 0
	if in.Display != nil {
		display = *in.Display
	}
	ctx, cancel := context.WithTimeout(ctx, targetWait)
	defer cancel()
	var t deviceapi.Tree
	if a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		t, err = c.Tree(ctx, &display, tool != "device_act")
		return err
	}) != nil {
		return "", "", false
	}
	name, pkg := TargetIn(t, display, tool, in.X, in.Y)
	if tool == "device_act" {
		name = actName(t, in.Selector)
	}
	return name, pkg, true
}

func actName(t deviceapi.Tree, sel agenttools.Selector) string {
	n, _ := onScreen(t, sel)
	if n == nil {
		return ""
	}
	if n.Password {
		return n.Name
	}
	return strings.TrimSpace(strings.Join(slices.Compact([]string{n.Name, n.Text, n.Desc}), " "))
}

// TargetIn finds the element under a point and the app of the topmost application window of the display.
func TargetIn(t deviceapi.Tree, display int, tool string, x, y int) (string, string) {
	pkg, layer := "", -1
	for _, w := range t.Windows {
		if w.Display == display && w.Type == "application" && w.Layer > layer {
			pkg, layer = w.Package, w.Layer
		}
	}
	if tool == "device_act" || tool == "device_key" {
		return "", pkg
	}
	best, area := "", -1
	var walk func(ns []deviceapi.Node)
	walk = func(ns []deviceapi.Node) {
		for _, n := range ns {
			b := n.Bounds
			if len(b) == 4 && x >= b[0] && x < b[2] && y >= b[1] && y < b[3] {
				text := n.Name
				if text == "" {
					text = n.Text
				}
				if text == "" {
					text = n.Desc
				}
				if a := (b[2] - b[0]) * (b[3] - b[1]); text != "" && (area < 0 || a <= area) {
					best, area = text, a
				}
				if n.Password {
					best = ""
				}
			}
			walk(n.Children)
		}
	}
	for _, w := range t.Windows {
		if w.Display == display {
			walk(w.Nodes)
		}
	}
	return best, pkg
}
