package app

import (
	"fmt"
	"testing"

	"github.com/popcan-app/popcan/internal/runs"
)

func TestAServiceDoesNotFillTheInboxPastItsLimit(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	key := e.service("texts", `{"name":"texts","title":"Texts","limits":{"perMinute":60,"perDay":100,"sendsPerDay":1},"tools":[{"name":"text","function":"texts#text","rights":{"needs":["sms.send"],"hosts":[],"risk":["sends"],"mutates":true}}]}`)
	s := e.program("texts", key)
	send := func(text string) string {
		res, out := e.call(s, "text", map[string]any{"texts": []string{text}})
		id, _ := out["run"].(string)
		if id == "" {
			t.Log(said(res))
		}
		return id
	}
	send("one")
	for i := range 5 {
		if id := send(fmt.Sprintf("more %d", i)); id == "" || e.settled(id).Status != runs.StatusWaiting {
			t.Fatal("does not wait for the owner:", i)
		}
	}
	if id := send("too many"); id != "" && e.settled(id).Status != runs.StatusFailed {
		t.Fatal("went on past the list of requests")
	}
	if n := len(e.waiting()); n != 5 {
		t.Fatalf("%d requests wait", n)
	}
}
