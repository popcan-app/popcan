package backup

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/backup/places"
)

func TestWhatIsNotBuiltSaysSo(t *testing.T) {
	r := rigged(t)
	for _, kind := range []places.Kind{places.KindGoogle, places.KindDropbox, places.KindOneDrive, places.KindWebDAV, places.KindMachine} {
		in := BackupPlaceInput{Kind: string(kind), Name: "far"}
		if _, err := r.SavePlace(t.Context(), "", in); wantCode(err) != http.StatusNotImplemented {
			t.Errorf("a place of the kind %s: %v", kind, err)
		}
		if _, err := r.UsePlace(t.Context(), in); wantCode(err) != http.StatusNotImplemented {
			t.Errorf("a backup at a place of the kind %s: %v", kind, err)
		}
	}
	if x, err := r.Clouds(t.Context()); err != nil || len(x.Items) != 0 || x.Own {
		t.Errorf("offers %v, %v", x, err)
	}
	on, off := true, false
	plan := BackupPlanChange{Preset: "light", Schedule: "0 18 * * *", Places: []string{places.Here}, Sound: &on}
	if _, err := r.SetPlan(t.Context(), plan); wantCode(err) != http.StatusNotImplemented {
		t.Errorf("recordings: %v", err)
	}
	plan.Sound = &off
	if got, err := r.SetPlan(t.Context(), plan); err != nil || got.Sound {
		t.Errorf("without recordings: %v, %v", got.Sound, err)
	}
}

func wantCode(err error) int {
	if s, ok := ownErr(err).(interface{ GetStatus() int }); ok { //nolint:errorlint // ownErr answers it unwrapped
		return s.GetStatus()
	}
	return 0
}

func TestTheChoiceOfRecordingsStays(t *testing.T) {
	r := rigged(t)
	plan, err := r.Plan(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	plan.Sound = true
	if err := r.putPlan(t.Context(), ThingPopcan, plan); err != nil {
		t.Fatal(err)
	}
	got, err := r.SetPlan(t.Context(), BackupPlanChange{Preset: "full", Schedule: "0 18 * * *", Places: []string{places.Here}})
	if err != nil || !got.Sound {
		t.Errorf("a plan that does not name them turned them off: %v", err)
	}
}

func TestWhoMaySignInAndPutPartsBack(t *testing.T) {
	r, si := rigged(t), &signIns{}
	e := apitest.New(t)
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	window := func(context.Context) time.Duration { return 10 * time.Minute }
	RegisterSignIns(e.API, r, si, window, func() time.Time { return now })
	RegisterParts(e.API, r, si, window, func() time.Time { return now })
	e.Start()
	e.Owner()
	session := e.Token
	_, token, err := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"backups.*"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		method, path, body string
		recent             bool
		want               int
	}{
		{http.MethodGet, "backups-places-clouds", "", false, http.StatusOK},
		{http.MethodPost, "backups-places-sign-in", `{"cloud":"google"}`, true, http.StatusNotImplemented},
		{http.MethodGet, "backups-places-sign-in/x", "", false, http.StatusNotFound},
		{http.MethodPost, "backups-places-sign-in/x/code", `{"code":"y"}`, false, http.StatusNotFound},
		{http.MethodDelete, "backups-places-sign-in/x", "", false, http.StatusNotFound},
		{http.MethodGet, "backups-parts", "", false, http.StatusOK},
		{http.MethodGet, "backups-parts/of/x", "", false, http.StatusNotImplemented},
		{http.MethodPost, "backups-parts", `{"backup":"b","kind":"app","what":"com.example"}`, true, http.StatusNotImplemented},
		{http.MethodPost, "backups-parts/x/undo", "", true, http.StatusNotFound},
		{http.MethodDelete, "backups-parts/x", "", false, http.StatusNotFound},
	} {
		ask := func(who string, at time.Time) int {
			si.at, e.Token = at, who
			code, _ := e.Do(c.method, "/api/v1/"+c.path, c.body)
			return code
		}
		if got := ask(token, now); got != http.StatusForbidden {
			t.Errorf("%s %s for a token: %d", c.method, c.path, got)
		}
		if got := ask(session, now); got != c.want {
			t.Errorf("%s %s for the owner: %d, want %d", c.method, c.path, got, c.want)
		}
		if got := ask(session, now.Add(-time.Hour)); (got == http.StatusPreconditionRequired) != c.recent {
			t.Errorf("%s %s after an old sign-in: %d", c.method, c.path, got)
		}
	}
}
