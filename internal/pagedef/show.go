package pagedef

import (
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

// Tap is one thing the owner can press on a page. Its id follows from what it does and says together with what stands
// above it, not from its place: while it exists, a press means what its viewer saw.
type Tap struct {
	ID     string
	Ask    bool
	Action string
	Label  string
	// Open is the page of the panel it leads to, for a widget's open: action.
	Open   string
	Params map[string]any
	Fields []widgetdef.Field
	From   string
	// Text is the suggested question of an ask.
	Text string
	// Capture is the mode of a capture block, whose function gets the picture.
	Capture string
}

func short(parts ...any) string {
	raw, _ := json.Marshal(parts)
	sum := sha256.Sum256(raw)
	return strings.ToLower(base32.StdEncoding.EncodeToString(sum[:10]))
}

// Show is the page as the panel draws it, with its pictures as paths and an id for everything that can be pressed, and
// the list of those. maker names the skill on its widgets.
func (p Page) Show(maker string, look widgetdef.Look) (Page, []Tap, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return Page{}, nil, ErrInvalid
	}
	out, err := Parse(string(raw))
	if err != nil {
		return Page{}, nil, err
	}
	s := &shower{maker: maker, look: look, sources: map[string]string{}}
	out.Walk(func(b *PageBlock) {
		if b.Type == TypeTable {
			s.sources[b.ID], b.Source = b.Source, ""
		}
	})
	if err := s.blocks(out.Blocks, []string{out.Title}); err != nil {
		return Page{}, nil, err
	}
	return out, s.taps, nil
}

type shower struct {
	maker string
	look  widgetdef.Look
	taps  []Tap
	// sources are the queries of the tables by id.
	sources map[string]string
}

// named adds what stands around a press to its id. A press that changes a kept value means the same under any words.
func named(action, id string, near []string) string {
	if widgetdef.IsState(action) {
		return short(id)
	}
	return short(id, near)
}

func (s *shower) add(t Tap, parts ...any) string {
	if widgetdef.IsState(t.Action) {
		t.ID = short(t.Action, t.Label)
		s.taps = append(s.taps, t)
		return t.ID
	}
	head := []any{t.Ask, t.Action, t.Label, t.Params, t.Fields, t.From, t.Text}
	if t.Capture != "" {
		head = append(head, "capture", t.Capture)
	}
	t.ID = short(append(head, parts...)...)
	s.taps = append(s.taps, t)
	return t.ID
}

func (s *shower) blocks(bs []PageBlock, near []string) error {
	head := slices.Clone(near)
	for i := range bs {
		b := &bs[i]
		switch b.Type {
		case TypeHeading:
			near = append(slices.Clone(head), b.Text)
		case TypeText:
			near = append(slices.Clone(near), short(b.Text))
		case TypeGrid:
			items := short(b.Items)
			for j := range b.Items {
				it := &b.Items[j]
				if it.Button != nil {
					it.Button.Tap = s.add(Tap{Action: it.Button.Action, Label: it.Button.Label, Params: withID(it.Button.Params, it.ID)}, it.Title, it.Detail, it.Value, it.Tag, near)
				}
				it.Image = media(it.Image)
			}
			near = append(slices.Clone(near), items)
		case TypeImage:
			b.Src = media(b.Src)
		case TypeWidget:
			drawn := short(b.Widget)
			b.Widget.Maker = s.maker
			w, err := widgetdef.RenderWith(*b.Widget, s.look)
			if err != nil {
				return fmt.Errorf("%w: %w", ErrInvalid, err)
			}
			b.Widget, b.Taps = &w, widgetdef.TapIDs(w)
			ids := map[string]string{}
			for _, t := range widgetdef.Taps(w) {
				ids[t.ID] = named(t.Action, t.ID, near)
				tap := Tap{ID: ids[t.ID], Action: t.Action, Label: t.Label, Fields: t.Fields}
				if t.Kind == widgetdef.TapItem {
					tap.Params = map[string]any{"id": t.Item}
				}
				if page, ok := widgetdef.OpenPage(t.Action); ok {
					tap.Open, tap.Action = page, ""
				}
				s.taps = append(s.taps, tap)
			}
			for at, id := range b.Taps {
				b.Taps[at] = ids[id]
			}
			near = append(slices.Clone(near), drawn)
		case TypeTabs:
			for j := range b.Tabs {
				if err := s.blocks(b.Tabs[j].Blocks, append(slices.Clone(near), b.Tabs[j].Label)); err != nil {
					return err
				}
			}
		case TypeButton:
			b.Tap = s.add(Tap{Action: b.Action, Label: b.Label, Params: b.Params, Fields: b.Fields, From: b.From}, b.Variant, near, s.sources[b.From])
		case TypeAsk:
			b.Tap = s.add(Tap{Ask: true, Label: b.Label, From: b.From, Text: b.Text}, near)
		case TypeCapture:
			b.Tap = s.add(Tap{Action: b.Action, Label: b.Label, Capture: b.Mode}, near)
		}
	}
	return nil
}

// Numbered is a shown page with other ids for its presses, given by name; the page itself stays as it is.
func (p Page) Numbered(name func(id string) string) Page {
	p.Blocks = numbered(p.Blocks, name)
	return p
}

func numbered(bs []PageBlock, name func(id string) string) []PageBlock {
	out := slices.Clone(bs)
	for i := range out {
		b := &out[i]
		b.Tap, b.Taps = name(b.Tap), widgetdef.NumberTaps(b.Taps, name)
		b.Items = slices.Clone(b.Items)
		for j := range b.Items {
			if b.Items[j].Button != nil {
				button := *b.Items[j].Button
				button.Tap = name(button.Tap)
				b.Items[j].Button = &button
			}
		}
		b.Tabs = slices.Clone(b.Tabs)
		for j := range b.Tabs {
			b.Tabs[j].Blocks = numbered(b.Tabs[j].Blocks, name)
		}
	}
	return out
}

func withID(params map[string]any, id string) map[string]any {
	out := map[string]any{"id": id}
	maps.Copy(out, params)
	return out
}

func media(ref string) string {
	if id, ok := assets.ParseRef(ref); ok {
		return widgetdef.MediaPrefix + id
	}
	return ref
}
