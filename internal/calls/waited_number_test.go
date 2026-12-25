package calls

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/voice"
)

func TestTheNumberOfAnAwaitedCaller(t *testing.T) {
	t.Parallel()
	const own, provider = "1001@pbx.example.com", "+4930123456"
	for _, c := range []struct{ typed, line, want string }{
		{"101", own, "101"},
		{"7", own, "7"},
		{"112", own, "112"},
		{" anna ", own, "anna"},
		{"front_door", own, "front_door"},
		{"0049 30 123456", own, "+4930123456"},
		{"030 123456", own, "030123456"},
		{"the door", own, ""},
		{"*97", own, ""},
		{"+", own, ""},
		{"1+2", own, ""},
		{"1234567890123456", own, ""},
		{"62266", provider, "62266"},
		{"101", provider, "101"},
		{"7", provider, ""},
		{"030 123456", provider, "+4930123456"},
		{"+1 (415) 555-0123", provider, "+14155550123"},
		{"anna", provider, ""},
		{"+1234567890123456", provider, ""},
	} {
		if got := waitedNumber(c.typed, c.line); got != c.want {
			t.Errorf("%q on %s: %q, want %q", c.typed, c.line, got, c.want)
		} else if got != "" && !samePeer(got, peerOf(voice.Party{Number: got}, c.line)) {
			t.Errorf("%q on %s waits for nobody", c.typed, c.line)
		}
	}
}

func FuzzWaitedNumber(f *testing.F) {
	for _, s := range []string{"101", "anna", "0049 30 123456", "+", "00", "*21#"} {
		f.Add(s, true)
		f.Add(s, false)
	}
	f.Fuzz(func(t *testing.T, typed string, own bool) {
		line := "+4930123456"
		if own {
			line = "1001@pbx.example.com"
		}
		if got := waitedNumber(typed, line); got != "" && !voice.ValidToken(got, 64) {
			t.Fatalf("%q is read as %q", typed, got)
		}
	})
}

func TestAWaitForAShortExtension(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	tr := e.trunk(t, SipTrunkInput{Name: "Office", Host: "pbx.example.com", Username: "1001", Password: "pw"})
	open := func(from string) (int, string) {
		code, body := e.a.Do(http.MethodPost, "/api/v1/calls/waits", `{"line":"`+tr.Line+`","mode":"number","from":"`+from+`"}`)
		return code, string(body)
	}
	if code, body := open("101"); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if w, ok := e.svc.waitOf(tr.Line, "101", false); !ok || w.From != "101" {
		t.Fatalf("the call of 101 does not belong to its wait: %+v", w)
	}
	if code, body := open("the door"); code != http.StatusUnprocessableEntity || !strings.Contains(body, "3 to 15 digits") {
		t.Fatalf("%d %s", code, body)
	}
	if _, err := e.svc.OpenWait(t.Context(), WaitInput{Line: tr.Line, Mode: "number", From: "#"}, ForTask{}); !errors.Is(err, ErrInvalid) || !errors.Is(err, ErrFrom) {
		t.Fatal(err)
	}
	if got := checkNumber("101", "1001@pbx.example.com"); got.to != "" || got.code != "emergency" {
		t.Fatalf("101 can be dialled: %+v", got)
	}
}
