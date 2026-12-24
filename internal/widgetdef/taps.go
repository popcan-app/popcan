package widgetdef

import (
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const (
	// ActionAnswer sends a choice or a text to whoever made the widget.
	ActionAnswer = "answer"
	openPrefix   = "open:"
	// DefaultMaker stands for a maker without a name.
	DefaultMaker = "Agent"
)

// Pages are the pages of the panel a widget may open.
var Pages = []string{"/achievements", "/backups", "/calendar", "/contacts", "/inbox", "/settings", "/stash", "/support", "/wallet"}

// OpenPage is the path of the panel an open: action leads to: a page of the panel, or a skill's page with its params.
func OpenPage(action string) (string, bool) {
	l, err := ParseLink(action)
	return l.Path(), err == nil
}

func IsOpen(action string) bool { return strings.HasPrefix(action, openPrefix) }

// may says what an action can be besides a skill function.
type may struct{ none, answer, open bool }

func (c *checker) faceAction(path, a string, m may) {
	if a == "" && m.none || a == ActionAnswer && m.answer || ValidRef(a) {
		return
	}
	if m.open && IsState(a) {
		_, err := ParseState(a)
		if se, ok := errors.AsType[*StateError](err); ok {
			c.refuse(path, "invalid", se.Hint)
		}
		return
	}
	if m.open && IsOpen(a) {
		_, err := ParseLink(a)
		var le *LinkError
		switch {
		case err == nil:
			return
		case strings.HasPrefix(a, pagePrefix) && errors.As(err, &le):
			c.refuse(path, "invalid", le.Hint)
			return
		}
	}
	want := "expected a skill function as slug#function"
	if m.answer {
		want += ", or answer to get it yourself"
	}
	if m.open {
		want += ", or open: with one of " + strings.Join(Pages, ", ") + ", or open:page:<module>/<page>?k=v"
	}
	if a == "" {
		c.refuse(path, "required", want)
		return
	}
	c.refuse(path, "invalid", want+", never a web address; got "+sent(a))
}

func blockID(b Block) string {
	switch v := b.(type) {
	case *Checklist:
		return v.ID
	case *Counter:
		return v.ID
	case *Choice:
		return v.ID
	}
	return ""
}

func short(parts ...string) string {
	raw, _ := json.Marshal(parts)
	sum := sha256.Sum256(raw)
	return strings.ToLower(base32.StdEncoding.EncodeToString(sum[:10]))
}

// StateKeys names the blocks whose value the server keeps, "" for the others. The block's id decides; without one its
// type, action and label do, so a block that now counts something else starts anew.
func StateKeys(bs Blocks) []string {
	out := make([]string, len(bs))
	seen := map[string]int{}
	for i, b := range bs {
		var parts []string
		switch v := b.(type) {
		case *Checklist:
			parts = []string{v.Action, v.Label}
		case *Counter:
			parts = []string{v.Action, v.Label}
		case *Choice:
			parts = []string{v.Action, v.Label}
		default:
			continue
		}
		if id := blockID(b); id != "" {
			out[i] = b.Type() + ":" + id
			continue
		}
		key := b.Type() + "~" + short(parts...)
		if seen[key]++; seen[key] > 1 {
			key += "~" + strconv.Itoa(seen[key])
		}
		out[i] = key
	}
	return out
}

const (
	TapCheck  = "check"
	TapCount  = "count"
	TapChoice = "choice"
	TapPrompt = "prompt"
	TapItem   = "item"
	TapButton = "button"
)

// Tap is one thing the owner can press on a shown widget.
type Tap struct {
	// At is the place in the definition, for a block of several things followed by # and the item or action.
	At string
	// ID follows from what the tap does and says, not from its place: while it exists, a tap means what its viewer saw.
	ID     string
	Kind   string
	Action string
	// State is the key of the block whose value the tap changes.
	State  string
	Item   string
	Label  string
	Step   float64
	Max    int
	Fields []Field
}

// Taps lists what can be pressed on a widget in its View form. Reveal blocks are not in it: their secret has its own call.
func Taps(w WidgetDefinition) []Tap {
	var out []Tap
	add := func(t Tap, parts ...string) {
		if IsState(t.Action) {
			// It counts from the value on the server, so it means the same under other words, and quick presses all count.
			parts = nil
		}
		t.ID = short(append([]string{t.Kind, t.Action, t.State, t.Item, t.Label}, parts...)...)
		out = append(out, t)
	}
	head := headline(w)
	above := short(head, listed(w.Blocks))
	if w.Face != nil {
		for _, part := range w.Face.parts("face") {
			for i, r := range part.rows {
				if r.Action != "" {
					add(Tap{At: idx(at(part.path, "rows"), i), Kind: TapButton, Action: r.Action, Label: r.Title}, r.Detail, r.Value, above)
				}
			}
			for i, b := range part.buttons {
				add(Tap{At: idx(at(part.path, "buttons"), i), Kind: TapButton, Action: b.Action, Label: b.Label, Fields: b.Fields}, plainJSON(b.Fields), above)
			}
		}
	}
	keys := StateKeys(w.Blocks)
	for i, b := range w.Blocks {
		p := idx("blocks", i)
		switch v := b.(type) {
		case *Scroll:
			for _, it := range v.Items {
				if it.Action != "" {
					add(Tap{At: p + "#" + it.ID, Kind: TapItem, Action: it.Action, Item: it.ID, Label: it.Title}, it.Detail, it.Value, v.Label)
				}
			}
		case *Checklist:
			for _, it := range v.Items {
				add(Tap{At: p + "#" + it.ID, Kind: TapCheck, Action: v.Action, State: keys[i], Item: it.ID, Label: it.Title}, it.Detail)
			}
		case *Counter:
			step := 1.0
			if v.Step != nil {
				step = *v.Step
			}
			add(Tap{At: p, Kind: TapCount, Action: v.Action, State: keys[i], Label: v.Label, Step: step}, number(step), v.Unit)
		case *Choice:
			for _, o := range v.Options {
				add(Tap{At: p + "#" + o.ID, Kind: TapChoice, Action: v.Action, State: keys[i], Item: o.ID, Label: o.Label}, v.Label)
			}
		case *Prompt:
			most := v.MaxLength
			if most == 0 {
				most = DefaultPrompt
			}
			add(Tap{At: p, Kind: TapPrompt, Action: v.Action, Label: v.Label, Max: most}, v.Button, v.To, v.Via, head)
		default:
			classicTaps(p, b, func(t Tap, parts ...string) { add(t, append(parts, head)...) })
		}
	}
	return out
}

// DefaultPrompt is the longest text of a prompt without maxLength, the kit's own.
const DefaultPrompt = 500

func classicTaps(p string, b Block, add func(t Tap, parts ...string)) {
	switch v := b.(type) {
	case *Row:
		for i, inner := range v.Blocks {
			classicTaps(idx(at(p, "blocks"), i), inner, add)
		}
	case *Button:
		add(Tap{At: p, Kind: TapButton, Action: v.Action, Label: v.Label, Fields: v.Fields}, plainJSON(v.Fields))
	case *CTA:
		add(Tap{At: p, Kind: TapButton, Action: v.Action, Label: v.Label, Fields: v.Fields}, v.Text, plainJSON(v.Fields))
	case *Shortcuts:
		for _, it := range v.Items {
			add(Tap{At: p + "#" + it.Action, Kind: TapButton, Action: it.Action, Label: it.Label}, it.ID)
		}
	case *Gallery:
		for _, it := range v.Items {
			if it.Action != "" {
				add(Tap{At: p + "#" + it.Action, Kind: TapButton, Action: it.Action, Label: it.Label}, it.ID)
			}
		}
	}
}

// headline is what a button or a text field is read together with: "Cancel" means another order once the title does.
func headline(w WidgetDefinition) string {
	if w.Face == nil {
		return short(w.Title, plainJSON(w.Blocks))
	}
	parts := []string{w.Title}
	for _, part := range w.Face.parts("face") {
		parts = append(parts, part.words.Label, part.words.Big, part.words.Title, part.words.Detail, plainJSON(part.rows))
	}
	return short(parts...)
}

// listed is what the maker wrote in the blocks a button of the face stands next to: "Order all" means another order once
// the list does. What the owner ticked is not in it.
func listed(bs Blocks) string {
	var parts []string
	for _, b := range bs {
		switch v := b.(type) {
		case *Text:
			parts = append(parts, v.Text)
		case *Scroll:
			for _, it := range v.Items {
				parts = append(parts, it.ID, it.Title, it.Detail, it.Value)
			}
		case *Checklist:
			for _, it := range v.Items {
				parts = append(parts, it.ID, it.Title, it.Detail)
			}
		}
	}
	return short(parts...)
}

func plainJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

// TapIDs is Taps by place, for the panel. The first of two things at one place counts, as in the kit.
func TapIDs(w WidgetDefinition) map[string]string {
	taps := Taps(w)
	out := make(map[string]string, len(taps))
	for _, t := range taps {
		if _, taken := out[t.At]; !taken {
			out[t.At] = t.ID
		}
	}
	return out
}

// Numbered gives ids made of a text other names, the same one for the same id. A hash of a text lets whoever may not read
// it guess it, so everyone but the owner's session, which alone may press, gets these.
func Numbered() func(id string) string {
	names := map[string]string{}
	return func(id string) string {
		if id == "" {
			return ""
		}
		if names[id] == "" {
			names[id] = "hidden" + strconv.Itoa(len(names)+1)
		}
		return names[id]
	}
}

// NumberTaps is taps with the ids of name, in the order of their places.
func NumberTaps(taps map[string]string, name func(id string) string) map[string]string {
	if taps == nil {
		return nil
	}
	out := make(map[string]string, len(taps))
	for _, at := range slices.Sorted(maps.Keys(taps)) {
		out[at] = name(taps[at])
	}
	return out
}

// Gives names the params a tap hands its function, as the server builds them.
func (t Tap) Gives() []string {
	switch t.Kind {
	case TapCheck:
		return []string{"id", "done"}
	case TapCount:
		return []string{"delta", "undo"}
	case TapChoice:
		return []string{"chosen"}
	case TapPrompt:
		return []string{"text"}
	case TapItem:
		return []string{"id"}
	}
	out := make([]string, 0, len(t.Fields))
	for _, f := range t.Fields {
		out = append(out, f.Name)
	}
	return out
}
