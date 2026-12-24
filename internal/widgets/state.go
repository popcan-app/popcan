package widgets

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/widgetdef"
)

const (
	maxPast    = 8
	maxOpen    = 8
	maxAnswers = 10
	echoFor    = 2 * time.Minute
	yes        = "1"
	no         = "0"
)

// WidgetAnswer is what the owner told the widget's maker through a block whose action is answer.
type WidgetAnswer struct {
	Block string `json:"block" doc:"The block's id, or its label when it has none"`
	ID    string `json:"id,omitempty" doc:"The chosen option"`
	Text  string `json:"text" doc:"The option's label or the text the owner typed"`
	At    int64  `json:"at"`
}

type pastValue struct {
	Value string `json:"v"`
	At    int64  `json:"t"`
}

// cell is one value the owner tapped. Base is what the maker last wrote there: while the maker repeats it the owner's
// value stays, any other value is the maker's word and replaces the cell.
type cell struct {
	Value string      `json:"v"`
	Base  string      `json:"b"`
	Prev  *string     `json:"u,omitempty"`
	Past  []pastValue `json:"p,omitempty"`
	Open  []string    `json:"o,omitempty"`
}

type state struct {
	Cells   map[string]cell `json:"cells,omitempty"`
	Answers []WidgetAnswer  `json:"answers,omitempty"`
	// Kept is what a view reads with useState.
	Kept widgetdef.Kept `json:"kept,omitzero"`
}

func readState(raw string) state {
	var st state
	if raw == "" || json.Unmarshal([]byte(raw), &st) != nil {
		return state{}
	}
	return st
}

func (st state) encode() string {
	if len(st.Cells) == 0 && len(st.Answers) == 0 && st.Kept.IsZero() {
		return ""
	}
	b, _ := json.Marshal(st)
	return string(b)
}

func boolText(v bool) string {
	if v {
		return yes
	}
	return no
}

func numText(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

func numOf(s string) (float64, bool) {
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil && !math.IsNaN(v) && math.Abs(v) <= widgetdef.MaxNumber
}

func rounded(v float64) float64 {
	if math.Abs(v) > 1e9 {
		return v
	}
	return math.Round(v*1e6) / 1e6
}

// written are the values of the blocks as the maker gave them, by cell.
func written(bs widgetdef.Blocks) map[string]string {
	out := map[string]string{}
	keys := widgetdef.StateKeys(bs)
	for i, b := range bs {
		switch v := b.(type) {
		case *widgetdef.Checklist:
			for _, it := range v.Items {
				out[cellKey(keys[i], it.ID)] = boolText(it.Done)
			}
		case *widgetdef.Counter:
			out[keys[i]] = numText(v.Value)
		case *widgetdef.Choice:
			out[keys[i]] = v.Chosen
		}
	}
	return out
}

func cellKey(block, item string) string { return block + " " + item }

// with is the blocks with what the owner tapped. shown adds the step that can be taken back, which only a View has.
func (st state) with(bs widgetdef.Blocks, shown bool) widgetdef.Blocks {
	if len(st.Cells) == 0 {
		return bs
	}
	out := slices.Clone(bs)
	keys := widgetdef.StateKeys(bs)
	for i, b := range bs {
		switch v := b.(type) {
		case *widgetdef.Checklist:
			cp := *v
			cp.Items = slices.Clone(v.Items)
			for j, it := range cp.Items {
				if c, ok := st.Cells[cellKey(keys[i], it.ID)]; ok {
					cp.Items[j].Done = c.Value == yes
				}
			}
			out[i] = &cp
		case *widgetdef.Counter:
			c, ok := st.Cells[keys[i]]
			n, isNum := numOf(c.Value)
			if !ok || !isNum {
				continue
			}
			cp := *v
			cp.Value = n
			if c.Prev != nil && shown {
				if before, ok := numOf(*c.Prev); ok && math.Abs(n-before) <= widgetdef.MaxNumber && n != before {
					step := rounded(n - before)
					cp.Undo = &step
				}
			}
			out[i] = &cp
		case *widgetdef.Choice:
			if c, ok := st.Cells[keys[i]]; ok && hasOption(v, c.Value) {
				cp := *v
				cp.Chosen = c.Value
				out[i] = &cp
			}
		}
	}
	return out
}

func hasOption(v *widgetdef.Choice, id string) bool {
	return id == "" || slices.ContainsFunc(v.Options, func(o widgetdef.Option) bool { return o.ID == id })
}

// after is the state once the maker sent these blocks: cells whose block or item is gone go with it.
func (st state) after(bs widgetdef.Blocks, now int64) state {
	out := state{Answers: st.Answers, Cells: map[string]cell{}}
	for key, base := range written(bs) {
		c, ok := st.Cells[key]
		if !ok {
			continue
		}
		switch at := echo(c, base, now); {
		case base == c.Base:
		case base == c.Value:
			c.Base, c.Past, c.Open = base, nil, nil
		case at >= 0:
			// A function answering an earlier tap is behind the owner, who has tapped again meanwhile.
			c.Base, c.Past = base, c.Past[at:]
			c.Open = c.Open[max(0, len(c.Open)-len(c.Past)):]
		default:
			continue
		}
		out.Cells[key] = c
	}
	for i, b := range bs {
		if v, ok := b.(*widgetdef.Choice); ok {
			key := widgetdef.StateKeys(bs)[i]
			if c, ok := out.Cells[key]; ok && !hasOption(v, c.Value) {
				delete(out.Cells, key)
			}
		}
	}
	return out
}

// afterSizes is after for a widget whose sizes differ: what the owner did stays as long as one of them still shows it.
func (st state) afterSizes(sizes []widgetdef.Blocks, now int64) state {
	out := state{Answers: st.Answers, Cells: map[string]cell{}}
	for _, bs := range sizes {
		for key, c := range st.after(bs, now).Cells {
			if _, ok := out.Cells[key]; !ok {
				out.Cells[key] = c
			}
		}
	}
	return out
}

func echo(c cell, v string, now int64) int {
	return slices.IndexFunc(c.Past, func(p pastValue) bool { return p.Value == v && now-p.At <= int64(echoFor/time.Second) })
}

// change is what one tap did to a cell, kept with the tap to take it back when its function fails.
type change struct {
	Cell   string `json:"cell"`
	Before string `json:"before"`
	After  string `json:"after"`
	Count  bool   `json:"count,omitempty"`
}

func (st *state) set(ch change, base string, undo bool, tap string, now int64) {
	c, ok := st.Cells[ch.Cell]
	if !ok {
		c = cell{Value: base, Base: base}
	}
	c.Past = append(slices.Clone(c.Past), pastValue{c.Value, now})
	c.Past = c.Past[max(0, len(c.Past)-maxPast):]
	c.Value, c.Prev = ch.After, nil
	if !undo {
		c.Prev = &ch.Before
	}
	c.Open = append(slices.Clone(c.Open), tap)
	c.Open = c.Open[max(0, len(c.Open)-maxOpen):]
	if st.Cells == nil {
		st.Cells = map[string]cell{}
	}
	st.Cells[ch.Cell] = c
}

// takeBack undoes one tap whose function did not do its work, without the taps made after it. What the maker wrote
// since then stays.
func (st *state) takeBack(ch change, tap string) bool {
	c, ok := st.Cells[ch.Cell]
	at := slices.Index(c.Open, tap)
	if !ok || at < 0 {
		return false
	}
	last := at == len(c.Open)-1
	c.Open = slices.Delete(slices.Clone(c.Open), at, at+1)
	switch {
	case ch.Count:
		now, ok1 := numOf(c.Value)
		from, ok2 := numOf(ch.Before)
		to, ok3 := numOf(ch.After)
		if !ok1 || !ok2 || !ok3 {
			return false
		}
		c.Value = numText(rounded(now - to + from))
	case last:
		c.Value = ch.Before
	}
	c.Prev = nil
	if c.Value == c.Base && len(c.Open) == 0 {
		delete(st.Cells, ch.Cell)
		return true
	}
	st.Cells[ch.Cell] = c
	return true
}

func (st *state) answer(a WidgetAnswer) {
	st.Answers = append(slices.Clone(st.Answers), a)
	st.Answers = st.Answers[max(0, len(st.Answers)-maxAnswers):]
}
