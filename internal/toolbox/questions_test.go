package toolbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func askBox(t *testing.T, o toolbox.Asker) *toolbox.Box {
	t.Helper()
	box, err := toolbox.Default(toolbox.Deps{Owner: o})
	if err != nil {
		t.Fatal(err)
	}
	return box
}

func TestAskOwnerStaysSmall(t *testing.T) {
	t.Parallel()
	for _, tl := range askBox(t, &fakeAsker{}).List(author) {
		if tl.Name == "ask_owner" && (len(tl.Description) > 420 || len(tl.Schema) > 1425) {
			t.Fatalf("description %d, schema %d bytes", len(tl.Description), len(tl.Schema))
		}
	}
}

func TestQuestionsAsModelsWriteThem(t *testing.T) {
	t.Parallel()
	const two = `q1 choice Which size? [M L] own`
	for name, tc := range map[string]struct{ args, want string }{
		"as asked for":        {`{"questions":[{"question":"Which size?","options":[{"label":"M"},{"label":"L"}]}]}`, two},
		"texts for options":   {`{"questions":[{"question":"Which size?","options":["M","L"]}]}`, two},
		"no list":             {`{"questions":{"question":"Which size?","options":["M","L"]}}`, two},
		"a list as text":      {`{"questions":"[{\"question\":\"Which size?\",\"options\":[\"M\",\"L\"]}]"}`, two},
		"flat":                {`{"question":"Which size?","options":["M","L"]}`, two},
		"a kind too":          {`{"question":"Which size?","options":["M","L"],"kind":"text"}`, two},
		"numbers":             {`{"question":"Which size?","options":[38,39]}`, `q1 choice Which size? [38 39] own`},
		"one option":          {`{"question":"Which size?","options":["M"],"several":true}`, `q1 text Which size? [] own`},
		"nothing but text":    {`{"questions":"Which size?"}`, `q1 text Which size? [] own`},
		"the best goes first": {`{"questions":[{"question":"Which size?","options":[{"label":"S"},{"label":"M","best":true,"description":"Fits"},{"label":"L","best":true}],"several":true}]}`, `q1 choice Which size? [M*(Fits) S L] several own`},
		"two":                 {`{"questions":[{"question":"When?","kind":"date"},{"question":"What for?","optional":true,"options":null}]}`, `q1 date When? [] own; q2 text What for? [] optional own`},
	} {
		f := &fakeAsker{}
		if _, err := askBox(t, f).Call(t.Context(), author, "ask_owner", json.RawMessage(tc.args)); err != nil || len(f.forms) != 1 {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var got []string
		for _, x := range f.forms[0].Fields {
			var options []string
			for _, o := range x.Options {
				s := o.Label
				if o.Best {
					s += "*"
				}
				if o.Note != "" {
					s += "(" + o.Note + ")"
				}
				options = append(options, s)
			}
			s := x.Name + " " + x.Kind + " " + x.Label + " [" + strings.Join(options, " ") + "]"
			if x.Several {
				s += " several"
			}
			if x.Optional {
				s += " optional"
			}
			if x.Own {
				s += " own"
			}
			got = append(got, s)
		}
		if s := strings.Join(got, "; "); s != tc.want {
			t.Errorf("%s: %s, want %s", name, s, tc.want)
		}
	}
	long := strings.Repeat("x", 81)
	for name, args := range map[string]string{
		"five questions":      `{"questions":["a","b","c","d","e"]}`,
		"a long option":       `{"question":"Which?","options":["` + long + `","L"]}`,
		"seven options":       `{"question":"Which?","options":["1","2","3","4","5","6","7"]}`,
		"an unknown property": `{"question":"Which?","colour":"red"}`,
		"no question":         `{"questions":[]}`,
		"an empty one":        `{"questions":[{"question":" "}]}`,
	} {
		f := &fakeAsker{}
		if _, err := askBox(t, f).Call(t.Context(), author, "ask_owner", json.RawMessage(args)); !errors.Is(err, toolbox.ErrArgs) || len(f.forms) != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
}

type answered struct {
	toolbox.Asker
	ask asks.Ask
}

func (a answered) Answer(context.Context, toolbox.Caller, string, time.Duration) (asks.Ask, error) {
	return a.ask, nil
}

func TestWhatAnAgentReadsOfAnAnswer(t *testing.T) {
	t.Parallel()
	fields := []askform.AskField{
		{Name: "q1", Kind: askform.KindChoice, Label: "Which size?", Options: askform.OptionsOf("M", "L"), Own: true},
		{Name: "q2", Kind: askform.KindChoice, Label: "Which colours?", Options: askform.OptionsOf("Black", "Red"), Several: true, Own: true},
	}
	for _, tc := range []struct {
		ask  asks.Ask
		want string
	}{
		{asks.Ask{Status: asks.StatusAnswered, Fields: fields, Answer: `{"q1":"M","q2":["Black","something dark green"]}`}, `"answers":[{"question":"Which size?","answer":"M"},{"question":"Which colours?","answer":["Black","something dark green"],"own":true}]`},
		{asks.Ask{Status: asks.StatusAnswered, Fields: fields, Answer: `{"_said":"Wait"}`}, `"said":"Wait","next":"The owner wrote this while`},
		{asks.Ask{Status: asks.StatusAnswered, Fields: []askform.AskField{{Name: "size", Kind: askform.KindSize}}, Answer: `{"size":"M"}`}, `"values":{"size":"M"}`},
		{asks.Ask{Kind: asks.KindQuestion, Status: asks.StatusPending, Fields: fields, Chat: "chat_1"}, "this chat goes on by itself"},
		{asks.Ask{Kind: asks.KindConfirm, Status: asks.StatusPending, Chat: "chat_1"}, "Then call ask_owner with the id to wait"},
	} {
		res, err := askBox(t, answered{ask: tc.ask}).Call(t.Context(), author, "ask_owner", json.RawMessage(`{"id":"ask_1"}`))
		if err != nil || !strings.Contains(res.Text, tc.want) {
			t.Errorf("%s lacks %s (%v)", res.Text, tc.want, err)
		}
	}
}

func FuzzMendQuestions(f *testing.F) {
	for _, s := range []string{`{"questions":"[{\"question\":\"a\"}]"}`, `{"question":{"question":null},"options":[1,null]}`, `{"questions":[[],7,{"options":{"best":true}}]}`} {
		f.Add([]byte(s))
	}
	box, err := toolbox.Default(toolbox.Deps{Owner: &fakeAsker{}})
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, args []byte) {
		if _, err := box.Call(t.Context(), author, "ask_owner", args); err != nil && err.Error() == "toolbox: tool failed" {
			t.Fatalf("%q", args)
		}
	})
}
