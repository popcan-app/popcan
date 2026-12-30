// Package pages is the Pages section of the panel: it shows what is stored of the pages skills draw, runs the functions
// behind their buttons the way a tap on a widget does, and hands picked rows to a chat of the owner.
package pages

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/barcode"
	"github.com/popcan-app/popcan/internal/pagedef"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/views"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

var (
	ErrNotFound = errors.New("pages: not found")
	// ErrParams is a page opened with params it does not declare.
	ErrParams = errors.New("pages: the page does not take these params")
	// ErrLink is a target that is not a link a widget may carry.
	ErrLink = errors.New("pages: not a link a widget may carry")
	// ErrNotDrawn is a look at a page with params it is not kept drawn with.
	ErrNotDrawn = errors.New("pages: the page is not drawn with these params; only the owner opening it asks for it to be drawn")
)

const (
	stateFor    = 10 * time.Minute
	maxDecoding = 2
)

// Skills is what pages need of the skills.
type Skills interface {
	Get(ctx context.Context, slug string) (skills.Skill, error)
}

// Chats opens a chat of the owner with the built-in agent.
type Chats interface {
	// Ready says why the agent cannot answer now, nil when it can.
	Ready(ctx context.Context) error
	Start(ctx context.Context, title, text string) (chat string, err error)
}

type Deps struct {
	Q      *db.Queries
	Views  *views.Service
	Skills Skills
	Chats  Chats
	Look   func(ctx context.Context) widgetdef.Look
	Hide   func([]byte) []byte
	Now    func() time.Time
	// Changed tells the open panels to look again.
	Changed func()
	// Pictures keeps what capture blocks bring; without it a capture is refused.
	Pictures Pictures
	// Scan reads the codes in a picture; barcode.Scan without it.
	Scan func(image.Image) ([]barcode.Found, error)
}

type Service struct {
	Deps
	writes sync.Mutex // one tap at a time
	// decoding holds the captures whose pictures are being read, a few at a time.
	decoding chan struct{}
	runner   widgets.Runner
	pay      widgets.Payments
}

func New(d Deps) *Service {
	if d.Hide == nil {
		d.Hide = func(b []byte) []byte { return b }
	}
	if d.Changed == nil {
		d.Changed = func() {}
	}
	return &Service{Deps: d, decoding: make(chan struct{}, maxDecoding)}
}

func (s *Service) SetRunner(r widgets.Runner)     { s.runner = r }
func (s *Service) SetPayments(p widgets.Payments) { s.pay = p }

// PageInfo is a page in a list.
type PageInfo struct {
	Skill       string `json:"skill"`
	Name        string `json:"name"`
	SkillName   string `json:"skillName"`
	Title       string `json:"title" doc:"The page's own, or its name while it was never drawn"`
	Icon        string `json:"icon,omitempty"`
	Description string `json:"description,omitempty"`
	RenderedAt  int64  `json:"renderedAt,omitempty" doc:"Absent when it was never drawn"`
	Error       string `json:"error,omitempty" doc:"Why the last try to draw it failed; what was drawn before stays"`
	ErrorAt     int64  `json:"errorAt,omitempty"`
	Paused      bool   `json:"paused,omitempty" doc:"Its skill is paused: the page is not drawn again and its buttons do nothing"`
	Clock       int    `json:"clock,omitempty" doc:"It shows the time, drawn again every so many minutes while it is open"`
	Weather     bool   `json:"weather,omitempty" doc:"It shows the weather"`
	Settings    bool   `json:"settings,omitempty" doc:"Whether it has settings: skills-settings"`
}

// PagePressed is what became of the last press of a button.
type PagePressed struct {
	Status string `json:"status" enum:"done,started,waiting,denied,failed,lost"`
	Run    string `json:"run,omitempty"`
	Inbox  string `json:"inbox,omitempty" doc:"The Inbox item where the owner confirms the payment"`
	At     int64  `json:"at"`
}

// PageShown is a page as it is stored, ready to draw.
type PageShown struct {
	PageInfo
	Params  string                 `json:"params,omitempty" doc:"The params it was opened with, as k=v&k=v sorted by key"`
	Waiting bool                   `json:"waiting,omitempty" doc:"It was never drawn with these params; the server draws it soon and says so like for any page drawn again"`
	Page    *pagedef.Page          `json:"page,omitempty" doc:"Absent when it was never drawn"`
	Pressed map[string]PagePressed `json:"pressed,omitempty" doc:"What became of the buttons pressed in the last minutes, by tap"`
}

// ForOthers is the page for everyone but the owner's session: ids of presses are made of what the page says, some of
// which may be hidden from the caller, and only the owner's session can press.
func (p PageShown) ForOthers() any { return p.Numbered() }

// Numbered is the page with other ids for its presses. A press of a button that is gone is left out.
func (p PageShown) Numbered() PageShown {
	name, ids := widgetdef.Numbered(), map[string]string{}
	if p.Page != nil {
		page := p.Page.Numbered(func(id string) string {
			ids[id] = name(id)
			return ids[id]
		})
		p.Page = &page
	}
	pressed := map[string]PagePressed{}
	for old, id := range ids {
		if is, ok := p.Pressed[old]; ok {
			pressed[id] = is
		}
	}
	p.Pressed = pressed
	return p
}

func (s *Service) info(ctx context.Context, r db.RenderedView, known map[string]skills.Skill) (PageInfo, *pagedef.Page) {
	sk, ok := known[r.Skill]
	if !ok {
		sk, _ = s.Skills.Get(ctx, r.Skill)
		known[r.Skill] = sk
	}
	out := PageInfo{Skill: r.Skill, Name: r.Name, SkillName: sk.Meta.Name, Title: strings.TrimPrefix(r.Name, "page_"), RenderedAt: r.RenderedAt, Error: r.Error, ErrorAt: r.ErrorAt, Paused: sk.Slug != "" && sk.State != skills.StateActive}
	if out.SkillName == "" {
		out.SkillName = r.Skill
	}
	for _, f := range sk.Functions {
		if f.Name == r.Name && f.View != nil {
			out.Clock, out.Weather = f.View.Clock, f.View.Weather
			out.Settings = len(f.View.Config) > 2
		}
	}
	if r.Tree == "" {
		return out, nil
	}
	p, err := pagedef.Parse(r.Tree)
	if err != nil {
		return out, nil
	}
	out.Title, out.Icon, out.Description = p.Title, p.Icon, p.Description
	return out, &p
}

// List is every page, by skill and name.
func (s *Service) List(ctx context.Context) ([]PageInfo, error) {
	rows, err := s.Q.ListPageViews(ctx)
	if err != nil {
		return nil, err
	}
	out, known := make([]PageInfo, 0, len(rows)), map[string]skills.Skill{}
	for _, r := range rows {
		i, _ := s.info(ctx, r, known)
		out = append(out, i)
	}
	return out, nil
}

// Get is a page as it is stored, drawn with the params of query. It draws nothing: a page never drawn with these params
// is asked of the views, which draw it on their next pass.
func (s *Service) Get(ctx context.Context, slug, name, query string) (PageShown, error) {
	return s.get(ctx, slug, name, query, true)
}

// Peek is Get for a caller who may not ask for params to be drawn: a page not kept drawn with the params of query
// answers ErrNotDrawn, and looking keeps no set of params drawn longer.
func (s *Service) Peek(ctx context.Context, slug, name, query string) (PageShown, error) {
	return s.get(ctx, slug, name, query, false)
}

func (s *Service) get(ctx context.Context, slug, name, query string, ask bool) (PageShown, error) {
	name, query, err := s.Open(ctx, slug, name, query)
	if err != nil {
		return PageShown{}, err
	}
	info, page, _, err := s.shown(ctx, slug, name, query)
	if errors.Is(err, ErrNotFound) && query != "" && !ask {
		return PageShown{}, ErrNotDrawn
	}
	waiting := false
	if errors.Is(err, ErrNotFound) && query != "" {
		if info, _, _, err = s.shown(ctx, slug, name, ""); errors.Is(err, ErrNotFound) {
			info, _ = s.info(ctx, db.RenderedView{Skill: slug, Name: name, Kind: scripthost.ViewPage}, map[string]skills.Skill{})
			err = nil
		}
		info.RenderedAt, info.Error, info.ErrorAt = 0, "", 0
		if waiting = s.Views.WantPage(ctx, slug, name, query); !waiting {
			info.Error = fmt.Sprintf("this page was asked for with more than %d new sets of params in the last hour; try again later", views.MaxAsks)
		}
	}
	if err != nil {
		return PageShown{}, err
	}
	if waiting || !ask {
		s.Views.SeenPage(slug, name)
	} else {
		s.Views.SeenPageWith(ctx, slug, name, query)
	}
	out := PageShown{PageInfo: info, Page: page, Params: query, Waiting: waiting}
	now := s.Now()
	rows, err := s.Q.RecentPageTaps(ctx, db.RecentPageTapsParams{Skill: slug, Page: name, Query: query, At: now.Add(-24 * time.Hour).Unix()})
	if err != nil {
		return PageShown{}, err
	}
	for _, r := range rows {
		open := r.Status == tapStarted || r.Status == tapWaiting && now.Unix()-r.At < int64(widgets.PaymentTTL/time.Second)
		if _, newer := out.Pressed[r.Action]; newer || !open && now.Unix()-r.At > int64(stateFor/time.Second) {
			continue
		}
		if out.Pressed == nil {
			out.Pressed = map[string]PagePressed{}
		}
		out.Pressed[r.Action] = PagePressed{Status: r.Status, Run: r.RunID, Inbox: r.Item, At: r.At}
	}
	return out, nil
}

// Open finds the page a link or the panel names, by the name of its function or the one links use, and checks the params
// of query against the ones it declares. It answers the function's name and the query in its one form.
func (s *Service) Open(ctx context.Context, slug, name, query string) (string, string, error) {
	if !widgetdef.ValidSlug(slug) || !widgetdef.ValidPageName(name) {
		return "", "", ErrNotFound
	}
	link := "open:page:" + slug + "/" + name
	if query != "" {
		link += "?" + query
	}
	l, err := widgetdef.ParseLink(link)
	if err != nil {
		return "", "", fmt.Errorf("%w: %w", ErrParams, err)
	}
	if _, err := s.Q.GetPageView(ctx, db.GetPageViewParams{Skill: slug, Name: name}); err == nil && query == "" {
		return name, "", nil
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", "", err
	}
	sk, err := s.Skills.Get(ctx, slug)
	if err != nil {
		return "", "", ErrNotFound
	}
	f, ok := sk.Page(name)
	if !ok {
		return "", "", ErrNotFound
	}
	if !views.Variant(sk, f, l.Query()) {
		return "", "", ErrParams
	}
	return f.Name, l.Query(), nil
}

func (s *Service) shown(ctx context.Context, slug, name, query string) (PageInfo, *pagedef.Page, []pagedef.Tap, error) {
	r, err := s.Q.GetPageView(ctx, db.GetPageViewParams{Skill: slug, Name: name, Size: query})
	if errors.Is(err, sql.ErrNoRows) {
		return PageInfo{}, nil, nil, ErrNotFound
	}
	if err != nil {
		return PageInfo{}, nil, nil, err
	}
	info, p := s.info(ctx, r, map[string]skills.Skill{})
	if p == nil {
		return info, nil, nil, nil
	}
	var look widgetdef.Look
	if s.Look != nil {
		look = s.Look(ctx)
	}
	if page, taps, err := p.Show(info.SkillName, look); err == nil {
		return info, &page, taps, nil
	}
	info.Error = cmp.Or(info.Error, "the stored page is not one this version can show")
	return info, nil, nil, nil
}

// picked checks the rows that go along with a press and answers them as the page shows them.
func (s *Service) picked(ctx context.Context, info PageInfo, query string, page *pagedef.Page, from string, keys []any) (rows []map[string]any, reason string, err error) {
	if from == "" {
		if len(keys) > 0 {
			return nil, widgets.ReasonInput, nil
		}
		return nil, "", nil
	}
	if len(keys) == 0 || len(keys) > pagedef.MaxPicked {
		return nil, widgets.ReasonInput, nil
	}
	seen := map[any]bool{}
	for _, k := range keys {
		switch k.(type) {
		case string, float64, bool:
		default:
			return nil, widgets.ReasonInput, nil
		}
		if seen[k] {
			return nil, widgets.ReasonInput, nil
		}
		seen[k] = true
	}
	b, ok := page.Find(from)
	if !ok || !b.Select {
		return nil, widgets.ReasonInput, nil
	}
	if b.Type == pagedef.TypeGrid {
		for _, k := range keys {
			i := slices.IndexFunc(b.Items, func(it pagedef.PageItem) bool { return it.ID == k })
			if i < 0 {
				return nil, widgets.ReasonChanged, nil
			}
			row := map[string]any{"id": b.Items[i].ID, "title": b.Items[i].Title}
			for name, v := range map[string]string{"detail": b.Items[i].Detail, "value": b.Items[i].Value, "tag": b.Items[i].Tag} {
				if v != "" {
					row[name] = v
				}
			}
			rows = append(rows, row)
		}
		return rows, "", nil
	}
	cols, found, err := s.Views.Picked(ctx, info.Skill, info.Name, query, from, keys)
	if errors.Is(err, views.ErrNotFound) {
		return nil, widgets.ReasonChanged, nil
	}
	if err != nil {
		return nil, "", err
	}
	for i, r := range found {
		row := map[string]any{}
		for j, c := range cols {
			label := c.Label
			if _, twice := row[label]; twice {
				label = c.Name
			}
			row[label] = r[j]
		}
		if _, taken := row["id"]; !taken {
			row["id"] = keys[i]
		}
		rows = append(rows, row)
	}
	return rows, "", nil
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
