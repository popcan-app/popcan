package spec

import (
	"slices"
	"testing"
)

func TestTheWaysOfMessagesStandApart(t *testing.T) {
	t.Parallel()
	ours := []Way{{WayMessages, MessagesPort}, {WayMail, MailPort}}
	for _, w := range AllWays() {
		for _, o := range ours {
			if w != o && (w.Name == o.Name || w.Port == o.Port) {
				t.Errorf("%+v and %+v", w, o)
			}
		}
	}
	for _, name := range []string{GivenMailHost, GivenMailPort, GivenMailFrom} {
		if !givenForm.MatchString(name) {
			t.Errorf("%s is no name of a given value", name)
		}
	}
	for _, w := range []string{WordMessages, WordOwnerMail} {
		if !IsWord(w) || slices.Contains(takenWords, w) {
			t.Errorf("%s cannot be a word of a step", w)
		}
	}
	if MessagesAt() != "popcan.internal:9002" {
		t.Error(MessagesAt())
	}
}

func TestAMailServerThatChangesNeedsTheOwner(t *testing.T) {
	t.Parallel()
	with := func(host string, args ...string) Plan {
		return Plan{
			App: "books", Services: []Service{{Name: "web"}}, Secrets: []Secret{{Name: "k", Ref: "stash:books/k"}},
			Mail: []Sending{{Set: map[string][]Var{"web": {{Name: "HOST", Value: Plain(host)}}}, Try: &Step{Run: &Run{Service: "web", Args: args}}}},
		}
	}
	weight := func(old, new Plan, what What) (out []Weight) {
		for _, c := range Diff(old, new) {
			if c.What == what {
				out = append(out, c.Weight)
			}
		}
		return out
	}
	if got := Diff(with("a", "x"), with("a", "x")); len(got) != 0 {
		t.Error(got)
	}
	if got := weight(with("a", "x"), with("b", "x"), Variables); !slices.Equal(got, []Weight{More}) {
		t.Error("another mail server", got)
	}
	if got := weight(with("a", "x"), with("a", "y"), SettingsChanged); !slices.Equal(got, []Weight{More}) {
		t.Error("another program", got)
	}
}
