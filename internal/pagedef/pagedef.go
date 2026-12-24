// Package pagedef is the form of a page that a skill draws: a small tree of blocks that the panel builds from its own
// parts. Everything in it is words, numbers and names; nothing in it acts by itself.
package pagedef

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

const (
	MaxRaw       = 512 << 10
	MaxStored    = 256 << 10
	MaxBlocks    = 200
	MaxTabs      = 12
	MaxTables    = 12
	MaxWidgets   = 40
	MaxItems     = 200
	MaxText      = 20000
	MaxWords     = 60000
	MaxParams    = 4 << 10
	MaxParamKeys = 24
	// MaxPicked is how many rows one button or question takes.
	MaxPicked = 50
	// PickedParam holds the keys of the rows a button acts on.
	PickedParam = "ids"

	TypeText    = "text"
	TypeHeading = "heading"
	TypeTable   = "table"
	TypeGrid    = "grid"
	TypeWidget  = "widget"
	TypeTabs    = "tabs"
	TypeImage   = "image"
	TypeButton  = "button"
	TypeAsk     = "ask"
	TypeCapture = "capture"

	tapRows   = "rows"
	tapAsk    = "ask"
	maxDepth  = 1
	maxTitle  = 80
	maxLabel  = 60
	maxLine   = 160
	maxDetail = 300
	maxAsk    = 1000
)

var ErrInvalid = errors.New("pagedef: invalid page")

var (
	idRe   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,39}$`)
	nameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

	members = map[string][]string{
		TypeText:    {"text"},
		TypeHeading: {"level", "text"},
		TypeTable:   {"id", "select", "table"},
		TypeGrid:    {"id", "select", "empty", "items"},
		TypeWidget:  {"widget"},
		TypeTabs:    {"tabs"},
		TypeImage:   {"src", "alt", "caption"},
		TypeButton:  {"label", "action", "params", "fields", "variant", "from"},
		TypeAsk:     {"label", "text", "from"},
		TypeCapture: {"mode", "action", "label"},
	}
	// stored are the members the server adds before it keeps a page.
	stored = map[string][]string{TypeTable: {"title", "source"}}

	// CaptureModes are what a capture block asks the owner for: a page of paper, a code, or any photo.
	CaptureModes = []string{"document", "qr", "photo"}

	// Their values are kept for a card of the home panel, so a page has buttons with fields instead.
	stateful = []string{"check", "counter", "choice", "prompt", "reveal"}
)

// Page is what a page holds. Stored, its pictures are asset refs; shown, they are paths of this server.
type Page struct {
	Title       string      `json:"title"`
	Icon        string      `json:"icon,omitempty"`
	Description string      `json:"description,omitempty"`
	Blocks      []PageBlock `json:"blocks"`
	// States are the initial values its render read with useState. They are kept beside a page, not in it.
	States widgetdef.States `json:"-"`
}

// PageBlock is one part of a page; type says which of the other members it has.
type PageBlock struct {
	Type    string                      `json:"type" enum:"text,heading,table,grid,widget,tabs,image,button,ask,capture"`
	ID      string                      `json:"id,omitempty" doc:"Names a table or a grid: its rows are read and picked by it"`
	Text    string                      `json:"text,omitempty" doc:"Markdown in a text, plain words in a heading, the suggested question in an ask"`
	Level   int                         `json:"level,omitempty" doc:"2 or 3, for a heading"`
	Title   string                      `json:"title,omitempty" doc:"Of a table"`
	Select  bool                        `json:"select,omitempty" doc:"Whether rows can be picked"`
	Empty   string                      `json:"empty,omitempty"`
	Items   []PageItem                  `json:"items,omitempty"`
	Widget  *widgetdef.WidgetDefinition `json:"widget,omitempty"`
	Taps    map[string]string           `json:"taps,omitempty" doc:"What can be pressed in the widget, by its place"`
	Tabs    []PageTab                   `json:"tabs,omitempty"`
	Src     string                      `json:"src,omitempty"`
	Alt     string                      `json:"alt,omitempty"`
	Caption string                      `json:"caption,omitempty"`
	Label   string                      `json:"label,omitempty"`
	Action  string                      `json:"action,omitempty" doc:"The skill function a button runs, or the one a capture gives the picture to"`
	Mode    string                      `json:"mode,omitempty" enum:"document,qr,photo" doc:"What a capture asks for"`
	Params  map[string]any              `json:"params,omitempty"`
	Fields  []widgetdef.Field           `json:"fields,omitempty"`
	Variant string                      `json:"variant,omitempty" enum:"primary,secondary,brand,agent,danger,ghost"`
	From    string                      `json:"from,omitempty" doc:"The table or grid whose picked rows go along"`
	Tap     string                      `json:"tap,omitempty" doc:"Names the button or the question for a press"`
	// Table is the query of a table on its way from the skill; it is kept apart from the page.
	Table json.RawMessage `json:"table,omitempty" hidden:"true"`
	// Source names the query of a table in what is stored; it is not shown.
	Source string `json:"source,omitempty" hidden:"true"`
}

type PageTab struct {
	Label  string      `json:"label"`
	Blocks []PageBlock `json:"blocks"`
}

// PageItem is one card of a grid.
type PageItem struct {
	ID     string      `json:"id"`
	Title  string      `json:"title"`
	Detail string      `json:"detail,omitempty"`
	Value  string      `json:"value,omitempty"`
	Tag    string      `json:"tag,omitempty"`
	Image  string      `json:"image,omitempty"`
	Button *PageButton `json:"button,omitempty"`
}

type PageButton struct {
	Label  string         `json:"label"`
	Action string         `json:"action"`
	Params map[string]any `json:"params,omitempty"`
	Tap    string         `json:"tap,omitempty"`
}

func bad(path, format string, a ...any) error {
	if path != "" {
		path += ": "
	}
	return fmt.Errorf("%w: %s%s", ErrInvalid, path, fmt.Sprintf(format, a...))
}

func strict(raw []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return errors.New("more than one value")
	}
	return nil
}

func words(err error) string { return strings.TrimPrefix(err.Error(), "json: ") }

// Decode reads what a page function of the skill slug answered. The queries of its tables come apart, by block id.
func Decode(raw json.RawMessage, slug string) (Page, map[string]json.RawMessage, error) {
	p, err := read(raw, MaxRaw, false)
	if err != nil {
		return Page{}, nil, err
	}
	c := &checker{slug: slug, states: p.States, sources: map[string]bool{}, tables: map[string]json.RawMessage{}}
	if err := c.page(&p); err != nil {
		return Page{}, nil, err
	}
	if b, err := json.Marshal(p); err != nil || len(b) > MaxStored {
		return Page{}, nil, bad("", "it takes more than %d KiB; name big tables instead of listing their rows", MaxStored>>10)
	}
	return p, c.tables, nil
}

// Parse reads a page that was stored.
func Parse(tree string) (Page, error) { return read([]byte(tree), MaxStored+MaxText, true) }

func read(raw []byte, most int, kept bool) (Page, error) {
	if len(raw) > most {
		return Page{}, bad("", "it is too large")
	}
	var in struct {
		Title       string            `json:"title"`
		Icon        string            `json:"icon"`
		Description string            `json:"description"`
		Blocks      []json.RawMessage `json:"blocks"`
		State       json.RawMessage   `json:"state"`
	}
	if err := strict(raw, &in); err != nil {
		return Page{}, bad("", "%s", words(err))
	}
	if kept && len(in.State) > 0 {
		return Page{}, bad("", "a stored page holds no values")
	}
	states, err := widgetdef.ParseStates(in.State)
	if err != nil {
		return Page{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	blocks, err := (&reader{kept: kept}).blocks("blocks", in.Blocks, 0)
	return Page{Title: in.Title, Icon: in.Icon, Description: in.Description, Blocks: blocks, States: states}, err
}

type reader struct {
	kept bool
	n    int
}

func (r *reader) blocks(path string, raws []json.RawMessage, depth int) ([]PageBlock, error) {
	out := make([]PageBlock, 0, min(len(raws), MaxBlocks))
	for i, raw := range raws {
		p := fmt.Sprintf("%s.%d", path, i)
		if r.n++; r.n > MaxBlocks {
			return nil, bad(p, "a page takes at most %d blocks", MaxBlocks)
		}
		b, err := r.block(p, raw, depth)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

func (r *reader) block(path string, raw json.RawMessage, depth int) (PageBlock, error) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil || keys == nil {
		return PageBlock{}, bad(path, "a block is an object")
	}
	var kind string
	_ = json.Unmarshal(keys["type"], &kind)
	allowed, known := members[kind]
	if !known {
		return PageBlock{}, bad(path, "its type is not one of text, heading, table, grid, widget, tabs, image, button, ask, capture")
	}
	if r.kept {
		allowed = slices.Concat(allowed, stored[kind])
	}
	for k := range keys {
		if k != "type" && !slices.Contains(allowed, k) {
			return PageBlock{}, bad(path, "%s takes %s, not %s", kind, strings.Join(members[kind], ", "), clip(k))
		}
	}
	tabs, own := keys["tabs"], keys["widget"]
	delete(keys, "tabs")
	delete(keys, "widget")
	rest, err := json.Marshal(keys)
	if err != nil {
		return PageBlock{}, bad(path, "it cannot be read")
	}
	var b PageBlock
	if err := strict(rest, &b); err != nil {
		return PageBlock{}, bad(path, "%s", words(err))
	}
	switch kind {
	case TypeWidget:
		b.Widget, err = r.widget(path, own)
	case TypeTabs:
		b.Tabs, err = r.tabs(path, tabs, depth)
	}
	return b, err
}

func (r *reader) widget(path string, raw json.RawMessage) (*widgetdef.WidgetDefinition, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, bad(path, "a widget needs widget")
	}
	if r.kept {
		var w widgetdef.WidgetDefinition
		if err := widgetdef.Decode(raw, &w); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return &w, nil
	}
	var def widgets.Definition
	if err := widgetdef.Decode(raw, &def); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	w, err := def.Stored("page")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &w, nil
}

func (r *reader) tabs(path string, raw json.RawMessage, depth int) ([]PageTab, error) {
	if depth >= maxDepth {
		return nil, bad(path, "tabs do not go into tabs")
	}
	var list []struct {
		Label  string            `json:"label"`
		Blocks []json.RawMessage `json:"blocks"`
	}
	if len(raw) > 0 {
		if err := strict(raw, &list); err != nil {
			return nil, bad(path, "%s", words(err))
		}
	}
	if len(list) == 0 || len(list) > MaxTabs {
		return nil, bad(path, "tabs takes 1 to %d of them", MaxTabs)
	}
	out := make([]PageTab, 0, len(list))
	for i, t := range list {
		bs, err := r.blocks(fmt.Sprintf("%s.tabs.%d.blocks", path, i), t.Blocks, depth+1)
		if err != nil {
			return nil, err
		}
		out = append(out, PageTab{Label: t.Label, Blocks: bs})
	}
	return out, nil
}

type checker struct {
	slug    string
	states  widgetdef.States
	words   int
	cards   int
	shots   int
	unnamed int
	taken   map[string]bool
	// sources are the tables and grids by id, true when their rows can be picked.
	sources map[string]bool
	tables  map[string]json.RawMessage
}

func (c *checker) page(p *Page) error {
	if err := c.line("title", p.Title, maxTitle, true); err != nil {
		return err
	}
	if p.Icon != "" && !slices.Contains(widgetdef.Icons, p.Icon) {
		return bad("icon", "use one of %s", strings.Join(widgetdef.Icons, ", "))
	}
	if err := c.line("description", p.Description, maxDetail, false); err != nil {
		return err
	}
	c.taken = map[string]bool{}
	if err := c.name("blocks", p.Blocks); err != nil {
		return err
	}
	if err := c.blocks("blocks", p.Blocks); err != nil {
		return err
	}
	return asksNoSecret("blocks", p.Blocks, []string{p.Title, p.Description})
}

// name settles the ids of tables and grids first, so that a button may stand before what it names.
func (c *checker) name(path string, bs []PageBlock) error {
	for i := range bs {
		b, p := &bs[i], fmt.Sprintf("%s.%d", path, i)
		for j, t := range b.Tabs {
			if err := c.name(fmt.Sprintf("%s.tabs.%d.blocks", p, j), t.Blocks); err != nil {
				return err
			}
		}
		if b.Type != TypeTable && b.Type != TypeGrid || b.ID == "" {
			continue
		}
		if !idRe.MatchString(b.ID) || c.taken[b.ID] {
			return bad(p, "id takes 1-40 characters a-z, A-Z, 0-9, _ and -, and each is used once")
		}
		c.taken[b.ID], c.sources[b.ID] = true, b.Select
	}
	return nil
}

func (c *checker) blocks(path string, bs []PageBlock) error {
	for i := range bs {
		if err := c.block(fmt.Sprintf("%s.%d", path, i), &bs[i]); err != nil {
			return err
		}
	}
	return nil
}

func (c *checker) block(path string, b *PageBlock) error {
	switch b.Type {
	case TypeText:
		return c.text(path+".text", b.Text, MaxText, true)
	case TypeHeading:
		if b.Level == 0 {
			b.Level = 2
		}
		if b.Level != 2 && b.Level != 3 {
			return bad(path+".level", "2 or 3")
		}
		return c.line(path+".text", b.Text, maxLine, true)
	case TypeTable:
		return c.table(path, b)
	case TypeGrid:
		return c.grid(path, b)
	case TypeWidget:
		return c.widget(path, b.Widget)
	case TypeTabs:
		for i := range b.Tabs {
			p := fmt.Sprintf("%s.tabs.%d", path, i)
			if err := c.line(p+".label", b.Tabs[i].Label, maxLabel, true); err != nil {
				return err
			}
			if err := c.blocks(p+".blocks", b.Tabs[i].Blocks); err != nil {
				return err
			}
		}
		return nil
	case TypeImage:
		if err := picture(path+".src", b.Src, true); err != nil {
			return err
		}
		if err := c.line(path+".alt", b.Alt, maxLine, true); err != nil {
			return err
		}
		return c.line(path+".caption", b.Caption, maxDetail, false)
	case TypeButton:
		return c.button(path, b)
	case TypeCapture:
		return c.capture(path, b)
	}
	if err := c.line(path+".label", b.Label, maxLabel, true); err != nil {
		return err
	}
	if err := c.text(path+".text", b.Text, maxAsk, false); err != nil {
		return err
	}
	return c.from(path, b.From)
}

func (c *checker) fresh(b *PageBlock) {
	if b.ID != "" {
		return
	}
	for b.ID == "" || c.taken[b.ID] {
		c.unnamed++
		b.ID = fmt.Sprintf("%s%d", b.Type, c.unnamed)
	}
	c.taken[b.ID] = true
}

func (c *checker) table(path string, b *PageBlock) error {
	c.fresh(b)
	if len(b.Table) == 0 || string(b.Table) == "null" {
		return bad(path, "a table needs the name of one in the skill's database")
	}
	if len(c.tables) == MaxTables {
		return bad(path, "a page takes at most %d tables", MaxTables)
	}
	c.tables[b.ID], b.Table = b.Table, nil
	return nil
}

func (c *checker) grid(path string, b *PageBlock) error {
	c.fresh(b)
	if err := c.line(path+".empty", b.Empty, maxLine, false); err != nil {
		return err
	}
	if len(b.Items) > MaxItems {
		return bad(path, "a grid takes at most %d items; use a table for more", MaxItems)
	}
	seen := map[string]bool{}
	for i := range b.Items {
		it, p := &b.Items[i], fmt.Sprintf("%s.items.%d", path, i)
		if it.ID == "" || len(it.ID) > 128 || !textcap.Valid(it.ID, 128) || strings.ContainsFunc(it.ID, unicode.IsControl) || seen[it.ID] {
			return bad(p, "id takes 1-128 characters, and each is used once")
		}
		seen[it.ID] = true
		for _, w := range []struct {
			name, text string
			most       int
			need       bool
		}{{"title", it.Title, maxLine, true}, {"detail", it.Detail, maxDetail, false}, {"value", it.Value, maxLabel, false}, {"tag", it.Tag, maxLabel, false}} {
			if err := c.line(p+"."+w.name, w.text, w.most, w.need); err != nil {
				return err
			}
		}
		if err := picture(p+".image", it.Image, false); err != nil {
			return err
		}
		if it.Button == nil {
			continue
		}
		if err := c.press(p+".button", it.Button.Label, it.Button.Action, "", it.Button.Params, nil); err != nil {
			return err
		}
	}
	return nil
}

func (c *checker) widget(path string, w *widgetdef.WidgetDefinition) error {
	if c.cards++; c.cards > MaxWidgets {
		return bad(path, "a page takes at most %d widgets and charts", MaxWidgets)
	}
	for _, b := range w.Blocks {
		if slices.Contains(stateful, b.Type()) {
			return bad(path, "a %s block keeps what the owner does with it on a card of the home panel; use a button with fields on a page", b.Type())
		}
	}
	for _, a := range widgetdef.Actions(w.Face, w.Blocks) {
		if l, err := widgetdef.ParseLink(a); err == nil {
			if l.IsPage() && c.slug != "" && l.Module != c.slug {
				return bad(path, "a page's widget opens only pages of its own skill")
			}
			continue
		}
		if widgetdef.IsState(a) {
			if err := c.state(path, a); err != nil {
				return err
			}
			continue
		}
		if err := c.own(path, a); err != nil {
			return err
		}
	}
	return nil
}

// capture is the one block of a page that takes a picture from the owner and gives it to a function of the skill.
func (c *checker) capture(path string, b *PageBlock) error {
	if c.shots++; c.shots > 1 {
		return bad(path, "a page holds at most one capture")
	}
	if !slices.Contains(CaptureModes, b.Mode) {
		return bad(path+".mode", "one of %s", strings.Join(CaptureModes, ", "))
	}
	if err := c.line(path+".label", b.Label, maxLabel, false); err != nil {
		return err
	}
	return c.own(path+".action", b.Action)
}

func (c *checker) state(path, action string) error {
	if err := c.states.CheckStates([]string{action}); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrInvalid, path, err)
	}
	return nil
}

func (c *checker) own(path, action string) error {
	if !widgetdef.ValidRef(action) {
		return bad(path, "an action is a skill function as slug#function, never a web address")
	}
	if c.slug != "" && !strings.HasPrefix(action, c.slug+"#") {
		return bad(path, "a page runs only functions of its own skill")
	}
	return nil
}

func (c *checker) button(path string, b *PageBlock) error {
	if widgetdef.IsState(b.Action) && b.From != "" {
		return bad(path+".from", "a button that changes a kept value takes no rows")
	}
	if err := c.from(path, b.From); err != nil {
		return err
	}
	if _, taken := b.Params[PickedParam]; taken && b.From != "" {
		return bad(path+".params", "%s holds the keys of the picked rows", PickedParam)
	}
	for _, f := range b.Fields {
		if _, both := b.Params[f.Name]; both || f.Name == PickedParam && b.From != "" {
			return bad(path+".fields", "%s is also in params", clip(f.Name))
		}
	}
	return c.press(path, b.Label, b.Action, b.Variant, b.Params, b.Fields)
}

// press checks a button with the rules of one on a widget.
func (c *checker) press(path, label, action, variant string, params map[string]any, fields []widgetdef.Field) error {
	if err := c.line(path+".label", label, maxLabel, true); err != nil {
		return err
	}
	if widgetdef.IsState(action) {
		if err := c.state(path+".action", action); err != nil {
			return err
		}
		if len(params) > 0 || len(fields) > 0 {
			return bad(path, "a button that changes a kept value sends nothing; leave params and fields out")
		}
		action = "page#state"
	} else if err := c.own(path+".action", action); err != nil {
		return err
	}
	w := widgetdef.WidgetDefinition{Version: widgetdef.Version, ID: "page", Title: "Page", Blocks: widgetdef.Blocks{&widgetdef.Button{Label: label, Action: action, Variant: variant, Fields: fields}}}
	if err := widgetdef.Check(&w, widgetdef.Stored); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if len(params) > MaxParamKeys {
		return bad(path+".params", "at most %d of them", MaxParamKeys)
	}
	for k := range params {
		if !nameRe.MatchString(k) || k == "__proto__" {
			return bad(path+".params", "%s is not a name", clip(k))
		}
	}
	if raw, err := json.Marshal(params); err != nil || len(raw) > MaxParams {
		return bad(path+".params", "it takes at most %d KiB", MaxParams>>10)
	}
	return nil
}

func (c *checker) from(path, id string) error {
	if id == "" {
		return nil
	}
	if picks, known := c.sources[id]; !known || !picks {
		return bad(path+".from", "it names no table or grid of the page with id and select")
	}
	return nil
}

func (c *checker) line(path, s string, most int, need bool) error {
	if strings.ContainsAny(s, "\n\t") {
		return bad(path, "it is one line")
	}
	return c.text(path, s, most, need)
}

func (c *checker) text(path, s string, most int, need bool) error {
	n := utf8.RuneCountInString(s)
	c.words += n
	switch {
	case !textcap.Valid(s, most):
		return bad(path, "it takes at most %d characters", most)
	case strings.ContainsFunc(s, unseen):
		return bad(path, "it has control characters")
	case need && strings.TrimSpace(s) == "":
		return bad(path, "it is missing")
	case c.words > MaxWords:
		return bad(path, "the page has more than %d characters of text; name big tables instead of listing their rows", MaxWords)
	}
	return nil
}

func unseen(r rune) bool {
	return unicode.IsControl(r) && r != '\n' && r != '\t' || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
}

func picture(path, src string, need bool) error {
	if src == "" && !need {
		return nil
	}
	if _, ok := assets.ParseRef(src); !ok {
		return bad(path, "expected asset:<sha256> from assets.save; web addresses are never shown")
	}
	return nil
}

func clip(s string) string { return fmt.Sprintf("%q", textcap.Line(s, 64)) }

// Walk visits every block, those in tabs after the tabs themselves.
func (p Page) Walk(f func(*PageBlock)) { walk(p.Blocks, f) }

func walk(bs []PageBlock, f func(*PageBlock)) {
	for i := range bs {
		f(&bs[i])
		for _, t := range bs[i].Tabs {
			walk(t.Blocks, f)
		}
	}
}

// Find is the table or the grid with an id.
func (p Page) Find(id string) (PageBlock, bool) {
	var out PageBlock
	found := false
	p.Walk(func(b *PageBlock) {
		if b.ID == id && id != "" && !found {
			out, found = *b, true
		}
	})
	return out, found
}

// Assets lists the ids of the pictures a page shows.
func (p Page) Assets() []string {
	var out []string
	add := func(ref string) {
		if id, ok := assets.ParseRef(ref); ok {
			out = append(out, id)
		}
	}
	p.Walk(func(b *PageBlock) {
		add(b.Src)
		for _, it := range b.Items {
			add(it.Image)
		}
		if b.Widget != nil {
			out = append(out, widgetdef.Assets(b.Widget.Face, b.Widget.Blocks)...)
		}
	})
	return out
}
