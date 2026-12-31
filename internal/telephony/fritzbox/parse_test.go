package fritzbox

import (
	"strings"
	"testing"
	"time"
)

func TestTheAnswerToAChallenge(t *testing.T) {
	// The example of the maker's own document.
	got, ok := answer("2$10000$5A1711$2000$5A1722", "1example!")
	if !ok || got != "5A1722$1798a1672bca7c6463d6b245f82b53703b0f50813401b03e4045a5861e689adb" {
		t.Fatal(got, ok)
	}
	for _, c := range []string{"", "1234abcd", "2$0$5A$1$5A", "2$1$zz$1$5A", "2$1$$1$5A", "2$99999999$5A$1$5A", "2$1$5A$-1$5A", "3$1$5A$1$5A", "2$1$5A$1$5A", "2$1000$5A$999$5A", "2$1$5A$1"} {
		if _, ok := answer(c, "x"); ok {
			t.Error(c)
		}
	}
}

func TestDates(t *testing.T) {
	want := time.Date(2026, 12, 30, 18, 51, 40, 0, time.UTC)
	for _, s := range []string{"2026-12-30T20:51:40+02:00", "2026-12-30T20:51:40+2", "2026-12-30T20:51:40+0200", "2026-12-30T18:51:40Z", "2026-12-30T13:51:40-5"} {
		if got := readDate(s); !got.Equal(want) {
			t.Error(s, got)
		}
	}
	for _, s := range []string{"", "2026-12-30", "T+1", "2026-12-30T20:51:40", strings.Repeat("1", 100)} {
		if got := readDate(s); !got.IsZero() {
			t.Error(s, got)
		}
	}
}

func TestNumbersInFull(t *testing.T) {
	for in, out := range map[[2]string]string{
		{"+37060000000", ""}: "+37060000000", {"0037060000000", ""}: "+37060000000", {"030 123456", "49"}: "+4930123456", {"030123456", ""}: "", {"123456", "49"}: "", {"", "49"}: "", {"+0123456789", ""}: "", {"0000", "49"}: "",
	} {
		if got := full(in[0], in[1]); got != out {
			t.Errorf("%v: %q", in, got)
		}
	}
}

func TestTries(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	var l Tries
	for range 5 {
		l = l.Failed(now)
	}
	if len(l) > MaxFailed+1 || !l.Held(now).Equal(now.Add(LockedFor)) || !l.Held(now.Add(LockedFor)).IsZero() || !(Tries{now}).Held(now).IsZero() {
		t.Fatal(l)
	}
}

func FuzzAnswers(f *testing.F) {
	f.Add("2$1$5A1711$1$5A1722")
	f.Add("2026-12-30T20:51:40+1")
	f.Add("button,dtmf;*13822")
	f.Add("button,dtmf,googleauth;3822")
	f.Add("<List><Item><Number>1</Number><X_AVM-DE_InComingNumbers><Item><Number>2</Number></Item></X_AVM-DE_InComingNumbers></Item></List>")
	f.Add("</List><a><b><c>x</c></b></a>")
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) < 60 {
			_, _ = answer(s, "x")
		}
		readDate(s)
		if a := ParseAsk(s); a.Dial != "" && !dialled.MatchString(a.Dial) {
			t.Fatal(a.Dial)
		}
		if a := parseState(s); a.Dial != "" && !dialled.MatchString(a.Dial) {
			t.Fatal(a.Dial)
		}
		if l, _ := items(s, 5); len(l) > 5 {
			t.Fatal(len(l))
		}
		_, _ = leaves([]byte(s))
		_, _ = readSession(200, []byte(s))
		_, _ = CleanAddress(s)
		parts := Parts(s)
		if n := len(parts); n > 1 && n <= MaxParts {
			for i := range parts {
				parts[i] = parts[i][len("1/2 "):]
			}
		}
		if strings.Join(parts, "") != s {
			t.Fatal("a text lost something")
		}
	})
}
