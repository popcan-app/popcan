package toolbox

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/asks"
)

const (
	maxQuestions     = 4
	maxAgentOptions  = 6
	maxAgentOption   = 80
	questionsMissing = "questions is empty; " + askHint
)

type askQuestion struct {
	Question string              `json:"question"`
	Options  []askform.AskOption `json:"options"`
	Several  bool                `json:"several"`
	Kind     string              `json:"kind"`
	Optional bool                `json:"optional"`
}

// askAnswer is what the owner answered to one question. Own says that their own words are in it.
type askAnswer struct {
	Question string `json:"question"`
	Answer   any    `json:"answer"`
	Own      bool   `json:"own,omitempty"`
}

func questionProps() prop {
	return array("", object("", map[string]prop{
		"question": str("", asks.MaxTitle),
		"options": array("2 to 6 answers; best marks the one you recommend", object("", map[string]prop{
			"label": str("", maxAgentOption), "note": str("What it means, one line", askform.MaxNote), "best": {"type": "boolean"},
		}, "label"), maxAgentOptions),
		"several":  {"type": "boolean", "description": "More than one option may be picked"},
		"kind":     enum("Of an answer without options", askform.KindText, askform.KindAddress, askform.KindDate, askform.KindNumber),
		"optional": {"type": "boolean"},
	}, "question"), maxQuestions)
}

// questionOf makes the card of an agent's questions. The owner may answer each in their own words.
func questionOf(in []askQuestion, text string) (Question, error) {
	if len(in) == 0 {
		return Question{}, fmt.Errorf("%w: %s", ErrArgs, questionsMissing)
	}
	q := Question{Text: text}
	titles := make([]string, 0, len(in))
	for i, x := range in {
		if strings.TrimSpace(x.Question) == "" {
			return Question{}, fmt.Errorf("%w: %s", ErrArgs, questionsMissing)
		}
		f := askform.AskField{Name: "q" + strconv.Itoa(i+1), Kind: askform.KindChoice, Label: x.Question, Options: x.Options, Several: x.Several, Optional: x.Optional, Own: true}
		if len(f.Options) == 0 {
			f.Kind, f.Several = x.Kind, false
			if f.Kind == "" {
				f.Kind = askform.KindText
			}
		}
		slices.SortStableFunc(f.Options, func(a, b askform.AskOption) int {
			switch {
			case a.Best == b.Best:
				return 0
			case a.Best:
				return -1
			}
			return 1
		})
		q.Fields = append(q.Fields, f)
		titles = append(titles, x.Question)
	}
	q.Title = strings.Join(titles, " ")
	return q, nil
}

func answersOf(a asks.Ask) ([]askAnswer, string) {
	given, said := askform.Read(a.Fields, a.Answer)
	out := make([]askAnswer, 0, len(given))
	for _, g := range given {
		out = append(out, askAnswer{Question: g.Field.Label, Answer: g.Value, Own: g.Typed != ""})
	}
	return out, said
}

// mendQuestions forgives what models get wrong: one question outside a list, a text for an option, a lone option.
func mendQuestions(args json.RawMessage) json.RawMessage {
	var in map[string]any
	d := json.NewDecoder(bytes.NewReader(args))
	d.UseNumber()
	if d.Decode(&in) != nil || in == nil {
		return args
	}
	list, ok := listOf(in["questions"])
	if flat, has := in["question"]; has && len(list) == 0 {
		q := map[string]any{"question": flat}
		if o, ok := flat.(map[string]any); ok {
			q = o
		}
		for _, k := range []string{"options", "several", "kind", "optional"} {
			if v, ok := in[k]; ok {
				q[k] = v
				delete(in, k)
			}
		}
		delete(in, "question")
		list, ok = []any{q}, true
	}
	if !ok {
		return args
	}
	for i, e := range list {
		if s, isText := e.(string); isText {
			e = map[string]any{"question": s}
			list[i] = e
		}
		if q, isObject := e.(map[string]any); isObject {
			mendQuestion(q)
		}
	}
	in["questions"] = list
	out, err := json.Marshal(in)
	if err != nil {
		return args
	}
	return out
}

// listOf reads a list, also one of a single element without its brackets or one written as text.
func listOf(v any) ([]any, bool) {
	if s, ok := v.(string); ok {
		if t := strings.TrimSpace(s); strings.HasPrefix(t, "[") || strings.HasPrefix(t, "{") {
			var inner any
			d := json.NewDecoder(strings.NewReader(t))
			d.UseNumber()
			if d.Decode(&inner) == nil {
				v = inner
			}
		}
	}
	switch x := v.(type) {
	case nil:
		return nil, false
	case []any:
		return x, true
	}
	return []any{v}, true
}

func mendQuestion(q map[string]any) {
	for k, v := range q {
		if v == nil {
			delete(q, k)
		}
	}
	options, _ := listOf(q["options"])
	best := false
	for i, e := range options {
		switch x := e.(type) {
		case string:
			options[i] = map[string]any{"label": x}
		case json.Number:
			options[i] = map[string]any{"label": x.String()}
		case map[string]any:
			if note, ok := x["description"]; ok && x["note"] == nil {
				x["note"] = note
				delete(x, "description")
			}
			for k, v := range x {
				if v == nil {
					delete(x, k)
				}
			}
			if x["best"] == true {
				if best {
					delete(x, "best")
				}
				best = true
			}
		}
	}
	if len(options) < 2 {
		delete(q, "options")
		delete(q, "several")
		if q["kind"] == askform.KindChoice {
			delete(q, "kind")
		}
		return
	}
	q["options"] = options
	delete(q, "kind")
}
