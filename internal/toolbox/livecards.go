package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/cards"
	"github.com/popcan-app/popcan/internal/pages"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

// ErrOwnerPresses is a press from anyone but the owner's own session (DECISIONS 141).
var ErrOwnerPresses = errors.New("only the owner's own session presses the buttons of a widget or a page; the owner can open it in the panel")

const (
	WidgetShow = "widget_show"
	widgetTap  = "widget_tap"
	PageShow   = "page_show"
	pagePress  = "page_press"
	pagesPath  = "/pages/"
)

// Pages is what the page card needs of the pages skills draw.
type Pages interface {
	Get(ctx context.Context, slug, name, query string) (pages.PageShown, error)
	// Peek is Get that never asks for a set of params to be drawn, for callers but the owner.
	Peek(ctx context.Context, slug, name, query string) (pages.PageShown, error)
	Press(ctx context.Context, slug, name string, in pages.PagePress) (pages.PageAnswer, error)
}

type widgetLive struct {
	widgets.PhoneSnapshot
	Title    string `json:"title"`
	CanPress bool   `json:"canPress"`
	Link     string `json:"link"`
	ReadAt   int64  `json:"readAt"`
}

type pageLive struct {
	Page     pages.PageShown `json:"page"`
	CanPress bool            `json:"canPress"`
	Link     string          `json:"link"`
	ReadAt   int64           `json:"readAt"`
}

type pressed struct {
	Outcome  string `json:"outcome"`
	Reason   string `json:"reason,omitempty"`
	Repeated bool   `json:"repeated,omitempty"`
	Run      string `json:"run,omitempty"`
	Inbox    string `json:"inbox,omitempty"`
	Open     string `json:"open,omitempty"`
}

func originOf(ctx context.Context) string {
	origin, _ := ctx.Value(originKey{}).(string)
	return origin
}

func liveWidgetTools(d Deps) []Tool {
	spec := &CardSpec{Name: cards.Widget, Calls: []string{WidgetShow, widgetTap}}
	return []Tool{{
		Name: WidgetShow, Scope: "widgets.read", NoClients: true, Card: spec,
		Description: "Show the owner a widget that exists, live: as the Overview draws it now, in one size (s, m or l; its own by default). The answer says everything it shows, with its tree as the panel draws it. In a chat that shows cards the card reads it again while it is open, and the owner can press its buttons there; nobody else can, you neither. To show a draft, use widget_preview.",
		Schema:      obj(map[string]prop{"id": widgetID(), "size": enum("The size to draw; the widget's own by default", "s", "m", "l")}, "id"),
		Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
			in, err := decode[struct {
				ID   string `json:"id"`
				Size string `json:"size"`
			}](args)
			if err != nil {
				return Result{}, err
			}
			return d.liveWidget(ctx, c, in.ID, in.Size)
		},
	}, {
		Name: widgetTap, Scope: "widgets.write", Mutates: true, Group: GroupCard, NoClients: true, Card: spec,
		Description: "Press something on a widget the widget card shows, once for a key. Only the owner's own session may press. For the widget card.",
		Schema: obj(map[string]prop{
			"id":      widgetID(),
			"action":  str("The id from the widget's taps", 16),
			"version": integer("The version of the widget the owner looked at", 0, 1<<53),
			"key":     str("Made anew for every press and sent again with a retry", 64),
			"size":    enum("The size the widget was shown in", "s", "m", "l"),
			"done":    {"type": "boolean", "description": "For a check: ticked or not"},
			"undo":    {"type": "boolean", "description": "For a check or a counter: take the last tap back"},
			"text":    str("For a prompt", 2000),
			"fields":  freeObject("For a button with fields: their values by name"),
		}, "id", "action", "version", "key"),
		Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
			if c.Kind != "owner" {
				return Result{}, ErrOwnerPresses
			}
			in, err := decode[struct {
				ID string `json:"id"`
				widgets.TapRequest
			}](args)
			if err != nil {
				return Result{}, err
			}
			a, err := d.Widgets.Tap(ctx, in.ID, in.TapRequest)
			if err != nil {
				return Result{}, err
			}
			return pressResult(ctx, pressed{a.Outcome, a.Reason, a.Repeated, a.Run, a.Inbox, a.Open})
		},
	}}
}

func pressResult(ctx context.Context, p pressed) (Result, error) {
	if p.Open != "" {
		p.Open = originOf(ctx) + p.Open
	}
	res, err := jsonText(p)
	if err != nil {
		return Result{}, err
	}
	res.Card = &Card{Name: cards.Widget, Data: json.RawMessage(res.Text)}
	return res, nil
}

// mayShow is who sees a widget in a card: its maker, the owner, and agents of the owner for a widget a skill draws.
func mayShow(c Caller, owner string) bool {
	return owner == c.widgetOwner() || c.Kind == "owner" || strings.HasPrefix(owner, "skill:") && !c.Lite && c.Client == ""
}

func (d Deps) liveWidget(ctx context.Context, c Caller, id, size string) (Result, error) {
	w, err := d.Widgets.Get(ctx, id)
	if err != nil {
		return Result{}, err
	}
	if !mayShow(c, w.Owner) {
		return Result{}, widgets.ErrNotFound
	}
	if size == "" {
		size = w.Size
		if size == "w" {
			size = "m"
		}
	}
	snap, err := d.Widgets.Render(ctx, id, "android", size)
	if err != nil {
		return Result{}, err
	}
	// A model gets the text and the brief, and may not guess a hidden value from the ids; only the owner's card needs them.
	seen, _, err := snap.SeenBy(d.Mask.Bytes)
	if err != nil {
		return Result{}, err
	}
	v := widgetLive{PhoneSnapshot: seen, Title: w.Title, Link: originOf(ctx) + "/", ReadAt: time.Now().Unix()}
	next := "The owner sees it in the card and may press its buttons there."
	if c.Kind != "owner" {
		next = "Only the owner's own session presses its buttons, in the panel or a card of a client signed in as the owner."
	}
	res, err := jsonText(struct {
		ID      string                     `json:"id"`
		Title   string                     `json:"title"`
		Size    string                     `json:"size"`
		Version int64                      `json:"version"`
		Tree    widgetdef.WidgetDefinition `json:"tree"`
		Links   []widgets.PhoneLink        `json:"links,omitempty"`
		Next    string                     `json:"next"`
	}{snap.ID, w.Title, snap.Size, snap.Version, snap.Tree, seen.Links, next})
	if err != nil {
		return Result{}, err
	}
	card := &Card{Name: cards.Widget, Private: d.mediaImages(snap.Tree)}
	if card.Data, err = json.Marshal(v); err != nil {
		return Result{}, err
	}
	if c.Kind == "owner" {
		v.PhoneSnapshot, v.CanPress, card.Brief = snap, true, card.Data
		if card.Data, err = json.Marshal(v); err != nil {
			return Result{}, err
		}
	}
	res.Card = card
	return res, nil
}

func livePageTools(d Deps) []Tool {
	spec := &CardSpec{Name: cards.Page, Calls: []string{PageShow, pagePress}}
	skill := str("The skill that draws the page", 48)
	page := str("The page's name, as links use it", 64)
	params := str("The page's params as k=v&k=v, only those the page declares", 1024)
	return []Tool{{
		Name: PageShow, Scope: "data.read", NoClients: true, Card: spec,
		Description: "Show the owner a page a skill draws, live, as the Pages section shows it now; with params when the page declares them. Nothing is drawn for it: only params the page is kept drawn with are shown; a new set is drawn once the owner opens it. The answer says everything it shows. In a chat that shows cards the card reads it again while it is open, and the owner can press its buttons there; nobody else can, you neither. Tables, questions to the agent and pictures to take are used in the panel.",
		Schema:      obj(map[string]prop{"skill": skill, "page": page, "params": params}, "skill", "page"),
		Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
			in, err := decode[struct {
				Skill  string `json:"skill"`
				Page   string `json:"page"`
				Params string `json:"params"`
			}](args)
			if err != nil {
				return Result{}, err
			}
			return d.livePage(ctx, c, in.Skill, in.Page, in.Params)
		},
	}, {
		Name: pagePress, Scope: "data.write", Mutates: true, Group: GroupCard, NoClients: true, Card: spec,
		Description: "Press a button of a page the page card shows, once for a key. Only the owner's own session may press. For the page card.",
		Schema: obj(map[string]prop{
			"skill":  skill,
			"page":   page,
			"params": params,
			"action": str("The tap of the button", 16),
			"key":    str("Made anew for every press and sent again with a retry", 64),
			"fields": freeObject("For a button with fields: their values by name"),
		}, "skill", "page", "action", "key"),
		Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
			if c.Kind != "owner" {
				return Result{}, ErrOwnerPresses
			}
			in, err := decode[struct {
				Skill  string                     `json:"skill"`
				Page   string                     `json:"page"`
				Params string                     `json:"params"`
				Action string                     `json:"action"`
				Key    string                     `json:"key"`
				Fields map[string]json.RawMessage `json:"fields"`
			}](args)
			if err != nil {
				return Result{}, err
			}
			a, err := d.Pages.Press(ctx, in.Skill, in.Page, pages.PagePress{Params: in.Params, Action: in.Action, Key: in.Key, Fields: in.Fields})
			if err != nil {
				return Result{}, err
			}
			res, err := pressResult(ctx, pressed{a.Outcome, a.Reason, a.Repeated, a.Run, a.Inbox, a.Open})
			if res.Card != nil {
				res.Card.Name = cards.Page
			}
			return res, err
		},
	}}
}

func (d Deps) livePage(ctx context.Context, c Caller, skill, name, params string) (Result, error) {
	get := d.Pages.Peek
	if c.Kind == "owner" {
		get = d.Pages.Get
	}
	p, err := get(ctx, skill, name, params)
	if err != nil {
		return Result{}, err
	}
	link := originOf(ctx) + pagesPath + url.PathEscape(p.Skill) + "/" + url.PathEscape(p.Name)
	if p.Params != "" {
		link += "?" + p.Params
	}
	seen := p.Numbered()
	v := pageLive{Page: seen, Link: link, ReadAt: time.Now().Unix()}
	next := "The owner sees it in the card and may press its buttons there."
	if c.Kind != "owner" {
		next = "Only the owner's own session presses its buttons, in the panel or a card of a client signed in as the owner."
	}
	res, err := jsonText(struct {
		pages.PageShown
		Link string `json:"link"`
		Next string `json:"next"`
	}{seen, link, next})
	if err != nil {
		return Result{}, err
	}
	card := &Card{Name: cards.Page, Private: d.mediaImages(p.Page)}
	if card.Data, err = json.Marshal(v); err != nil {
		return Result{}, err
	}
	if c.Kind == "owner" {
		v.Page, v.CanPress, card.Brief = p, true, card.Data
		if card.Data, err = json.Marshal(v); err != nil {
			return Result{}, err
		}
	}
	res.Card = card
	return res, nil
}

// mediaImages gives a card the pictures that a shown tree names by their /media/ paths, which a card cannot load.
func (d Deps) mediaImages(tree any) func(context.Context) map[string]any {
	return func(ctx context.Context) map[string]any {
		raw, err := json.Marshal(tree)
		if err != nil {
			return map[string]any{CardImages: map[string]string{}}
		}
		var v any
		if json.Unmarshal(raw, &v) != nil {
			return map[string]any{CardImages: map[string]string{}}
		}
		var ids []string
		mediaIn(v, &ids, 0)
		return map[string]any{CardImages: d.cardImages(ctx, ids)}
	}
}

const maxMediaDepth = 32

var pictureKeys = []string{"src", "image"}

func mediaIn(v any, ids *[]string, depth int) {
	if depth > maxMediaDepth || len(*ids) >= maxCardImages*4 {
		return
	}
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			mediaIn(e, ids, depth+1)
		}
	case map[string]any:
		for k, e := range x {
			s, ok := e.(string)
			if !ok {
				mediaIn(e, ids, depth+1)
				continue
			}
			if id, ok := strings.CutPrefix(s, widgetdef.MediaPrefix); ok && slices.Contains(pictureKeys, k) && assets.ValidID(id) {
				*ids = append(*ids, id)
			}
		}
	}
}
