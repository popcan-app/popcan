package admin

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestARestartNeedsTheOwnerAHostThatStartsItAgainAndNoWork(t *testing.T) {
	e, svc, si, now := env(t)
	const at = "/api/v1/system/restart"
	possible, busy, done := false, "", 0
	e.Owner()
	if c, b := e.Do(http.MethodPost, at, ""); c != http.StatusConflict || !strings.Contains(b, `"unavailable"`) {
		t.Fatalf("not wired: %d %s", c, b)
	}
	svc.SetRestart(Restart{
		Possible: func(context.Context) bool { return possible },
		Busy:     func(context.Context) string { return busy },
		Do:       func() { done++ },
		Stopped: func(context.Context) []AdminStopped {
			return []AdminStopped{{Kind: "run", ID: "run_1", Title: "weather/today"}}
		},
	})
	if c, b := e.Do(http.MethodPost, at, ""); c != http.StatusConflict || !strings.Contains(b, `"unavailable"`) {
		t.Fatalf("nothing starts it again: %d %s", c, b)
	}
	if c, b := e.Do(http.MethodGet, at, ""); c != http.StatusOK || !strings.Contains(b, `"possible":false`) || !strings.Contains(b, `"id":"run_1"`) {
		t.Fatalf("%d %s", c, b)
	}
	possible, busy = true, BusyBackup
	if c, b := e.Do(http.MethodPost, at, ""); c != http.StatusConflict || !strings.Contains(b, `"busy"`) || done != 0 {
		t.Fatalf("a backup is going on: %d %s", c, b)
	}
	busy = ""
	si.at = now.Add(-time.Hour)
	if c, _ := e.Do(http.MethodPost, at, ""); c != http.StatusPreconditionRequired || done != 0 {
		t.Fatalf("an old sign-in: %d", c)
	}
	si.at = now
	if c, _ := e.Do(http.MethodPost, at, ""); c != http.StatusNoContent || done != 1 {
		t.Fatalf("%d, %d restarts", c, done)
	}
	_, e.Token, _ = e.Auth.CreateAPIToken(t.Context(), "agent", []string{"*"})
	for _, m := range []string{http.MethodGet, http.MethodPost} {
		if c, _ := e.Do(m, at, ""); c != http.StatusForbidden || done != 1 {
			t.Fatalf("a token with every scope, %s: %d", m, c)
		}
	}
}
