package askform

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/textcap"
)

// Given is the answer to one field. Typed are the owner's own words, Picked the options they chose.
type Given struct {
	Field  AskField
	Value  any
	Picked []string
	Typed  string
}

// Read takes a decoded answer apart. said is the answer to the whole card, and then nothing else is given.
func Read(fields []AskField, answer string) (given []Given, said string) {
	var in map[string]json.RawMessage
	if json.Unmarshal([]byte(answer), &in) != nil {
		return nil, ""
	}
	if json.Unmarshal(in[Said], &said) == nil && said != "" {
		return nil, said
	}
	for _, f := range fields {
		raw, ok := in[f.Name]
		if !ok {
			continue
		}
		g := Given{Field: f}
		_ = json.Unmarshal(raw, &g.Value)
		var list []string
		switch v := g.Value.(type) {
		case string:
			list = []string{v}
		case []any:
			_ = json.Unmarshal(raw, &list)
		}
		for _, s := range list {
			switch {
			case has(f.Options, s):
				g.Picked = append(g.Picked, s)
			case len(f.Options) > 0 || f.Kind == KindText || f.Kind == KindAddress:
				g.Typed = s
			}
		}
		given = append(given, g)
	}
	return given, ""
}

func has(options []AskOption, label string) bool {
	for _, o := range options {
		if o.Label == label {
			return true
		}
	}
	return false
}

// Words is an answer as the owner would say it: the bare answer to one question, a line for each of several.
func Words(fields []AskField, answer string) string {
	given, said := Read(fields, answer)
	if said != "" {
		return said
	}
	lines := make([]string, 0, len(given))
	for _, g := range given {
		text := g.Words()
		if len(fields) > 1 {
			text = g.Field.Label + ": " + textcap.Line(text, MaxAnswer)
		}
		lines = append(lines, text)
	}
	return strings.Join(lines, "\n")
}

// Words is the answer to one field without its label.
func (g Given) Words() string {
	switch v := g.Value.(type) {
	case string:
		return v
	case bool:
		if v {
			return "Yes"
		}
		return "No"
	case []any:
		all := g.Picked
		if g.Typed != "" {
			all = append(slices.Clip(all), g.Typed)
		}
		return strings.Join(all, ", ")
	}
	b, _ := json.Marshal(g.Value)
	return string(b)
}
