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
