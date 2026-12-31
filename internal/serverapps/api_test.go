package serverapps_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
)

type fakeService struct {
	serverapps.Service
	calls []string
	ids   []string
	err   error
}

func (f *fakeService) said(call string, by serverapps.By) (serverapps.ServerJob, error) {
	f.calls = append(f.calls, call+" "+by.Key)
	return serverapps.ServerJob{ID: "j1", Steps: []serverapps.Step{}}, f.err
}

func (f *fakeService) List(context.Context) ([]serverapps.ServerApp, error) {
	return []serverapps.ServerApp{{ID: "notes", First: true}}, f.err
}

func (f *fakeService) Logs(_ context.Context, app string, q serverapps.ServerAppLogQuery) ([]run.Line, error) {
	if app != "notes" || q.Most != 200 || !q.Since.IsZero() {
		return nil, serverapps.ErrInvalid
	}
	return []run.Line{{Service: "web", Text: "hello"}}, f.err
}

func (f *fakeService) Apply(_ context.Context, app string, _ serverapps.ServerAppApply, by serverapps.By) (serverapps.ServerAppApplied, error) {
	j, err := f.said("apply "+app, by)
	return serverapps.ServerAppApplied{Job: &j}, err
}

func (f *fakeService) Start(_ context.Context, app string, by serverapps.By) (serverapps.ServerJob, error) {
	return f.said("start "+app, by)
}

func (f *fakeService) Remove(_ context.Context, app string, data bool, by serverapps.By) (serverapps.ServerJob, error) {
	if data {
		app += " with data"
	}
	return f.said("remove "+app, by)
}

func (f *fakeService) RemoveAll(_ context.Context, app string, by serverapps.By) (serverapps.ServerJob, error) {
	return f.said("remove "+app+" with buckets", by)
}

func (f *fakeService) ShowSecret(context.Context, string, string) (string, error) {
	return "secret-value", f.err
}

func (f *fakeService) Events(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func TestTheRightsOfServerApps(t *testing.T) {
	e, f := apitest.New(t), &fakeService{}
	on, recent := false, error(nil)
	serverapps.Register(e.API, f, func(context.Context) bool { return on }, func(context.Context) error { return recent })
	e.Start()
	owner := e.Owner()
	id, token, err := e.Auth.CreateAPIToken(t.Context(), "Claude", []string{"server.*"})
	if err != nil {
		t.Fatal(err)
	}
	do := func(as, method, path, body string, want int, says string) {
		t.Helper()
		e.Token = as
		if code, b := e.Do(method, path, body); code != want || !strings.Contains(b, says) {
			t.Errorf("%s %s: %d %s, want %d %s", method, path, code, b, want, says)
		}
	}
	const at = "/api/v1/server-apps"
	const away = "/api/v1/server-apps-away"
	for _, x := range partCalls {
		do(owner, x.method, at+"/notes"+x.path, x.body, http.StatusConflict, `"code":"off"`)
	}
	for _, x := range awayCalls {
		do(owner, x.method, away+x.path, x.body, http.StatusConflict, `"code":"off"`)
	}
	apply := `{"plan":"` + strings.Repeat("a", 64) + `"`
	do(owner, http.MethodGet, at, "", http.StatusConflict, `"code":"off"`)
	do(owner, http.MethodGet, serverapps.EventsPath, "", http.StatusConflict, "off")
	on = true
	do(owner, http.MethodGet, at, "", http.StatusOK, `"notes"`)
	do(token, http.MethodGet, at, "", http.StatusOK, `"notes"`)
	do(token, http.MethodGet, serverapps.EventsPath, "", http.StatusNoContent, "")
	do(token, http.MethodGet, at+"/notes/logs", "", http.StatusOK, "hello")
	do(token, http.MethodPost, at+"/notes/start", "", http.StatusOK, "j1")
	do(token, http.MethodPost, at+"/notes/apply", apply+`}`, http.StatusOK, "j1")
	do(token, http.MethodPost, at+"/notes/apply", apply+`,"yes":true}`, http.StatusForbidden, "")
	do(token, http.MethodPost, at+"/notes/apply", apply+`,"again":true}`, http.StatusForbidden, "")
	do(token, http.MethodPost, at+"/notes/apply", apply+`,"secrets":{"KEY":"x"}}`, http.StatusForbidden, "")
	do(token, http.MethodPost, at+"/notes/apply", apply+`,"machine":"attic"}`, http.StatusForbidden, "")
	do(token, http.MethodPost, at+"/notes/apply", apply+`,"storage":{"files":""}}`, http.StatusForbidden, "")
	do(owner, http.MethodPost, at+"/notes/apply", apply+`,"storage":{"files":""}}`, http.StatusOK, "j1")
	do(owner, http.MethodDelete, at+"/notes?data=true&buckets=true", "", http.StatusOK, "j1")
	do(owner, http.MethodDelete, at+"/notes?buckets=true", "", http.StatusUnprocessableEntity, "")
	do(token, http.MethodDelete, at+"/notes?data=true&buckets=true", "", http.StatusForbidden, "")
	do(token, http.MethodDelete, at+"/notes", "", http.StatusForbidden, "")
	do(token, http.MethodPost, at+"/notes/secrets/KEY/show", "", http.StatusForbidden, "")
	do(token, http.MethodPost, "/api/v1/server-jobs/j1/stop", "", http.StatusForbidden, "")
	do(owner, http.MethodPost, at+"/notes/apply", apply+`,"yes":true}`, http.StatusOK, "j1")
	do(owner, http.MethodPost, at+"/notes/secrets/KEY/show", "", http.StatusOK, "secret-value")
	for _, x := range partCalls {
		if want := http.StatusForbidden; !x.token {
			do(token, x.method, at+"/notes"+x.path, x.body, want, "")
		} else {
			do(token, x.method, at+"/notes"+x.path, x.body, http.StatusNotImplemented, `"code":"not-built"`)
		}
		do(owner, x.method, at+"/notes"+x.path, x.body, http.StatusNotImplemented, `"code":"not-built"`)
	}
	for _, x := range awayCalls {
		do(token, x.method, away+x.path, x.body, http.StatusForbidden, "")
		do(owner, x.method, away+x.path, x.body, http.StatusNotImplemented, `"code":"not-built"`)
	}
	for _, want := range []string{"keep aw_1", "bring aw_1"} {
		if !slices.Contains(f.ids, want) {
			t.Errorf("%q never came: %q", want, f.ids)
		}
	}
	do(token, http.MethodPost, at+"/notes/update", `{"plan":"`+strings.Repeat("a", 64)+`","yes":true}`, http.StatusForbidden, "")
	recent = huma.NewError(http.StatusPreconditionRequired, "sign in again")
	do(owner, http.MethodPost, at+"/notes/secrets/KEY/show", "", http.StatusPreconditionRequired, "")
	do(owner, http.MethodDelete, away+"/aw_1", "", http.StatusPreconditionRequired, "")
	do(owner, http.MethodDelete, at+"/notes?data=true", "", http.StatusPreconditionRequired, "")
	do(owner, http.MethodDelete, at+"/notes?data=true&buckets=true", "", http.StatusPreconditionRequired, "")
	for _, x := range partCalls {
		if x.recent {
			do(owner, x.method, at+"/notes"+x.path, x.body, http.StatusPreconditionRequired, "")
		}
	}
	do(owner, http.MethodDelete, at+"/notes", "", http.StatusOK, "j1")
	if want := "start notes token:" + id + ", apply notes token:" + id + ", apply notes owner, remove notes with buckets owner, apply notes owner, remove notes owner"; strings.Join(f.calls, ", ") != want {
		t.Errorf("%v", f.calls)
	}
	for err, want := range map[error]string{
		serverapps.ErrBusy: "busy", serverapps.ErrState: "state", serverapps.ErrTaken: "taken", serverapps.ErrChanged: "changed", serverapps.ErrKnown: "known",
		serverapps.ErrYes: "yes", serverapps.ErrValue: "value", serverapps.ErrUnavailable: "away",
		serverapps.ErrFit: "fit", serverapps.ErrParts: "parts", serverapps.ErrPack: "pack", serverapps.ErrThere: "there", serverapps.ErrNoPlace: "place", serverapps.ErrLost: "lost", serverapps.ErrSecure: "secure", serverapps.ErrBroken: "broken",
		run.ErrRegistry: "registry", run.ErrRegistryLimit: "registry-limit",
	} {
		f.err = err
		e.Token = owner
		if code, b := e.Do(http.MethodPost, at+"/notes/start", ""); code < 409 || !strings.Contains(b, `"code":"`+want+`"`) || strings.Contains(b, "serverapps:") || strings.Contains(b, "run:") {
			t.Errorf("%v: %d %s", err, code, b)
		}
	}
}

func TestEveryKindOfJobHasSteps(t *testing.T) {
	t.Parallel()
	for _, k := range append([]serverapps.JobKind{serverapps.Install, serverapps.Change, serverapps.Start, serverapps.Stop, serverapps.Restart, serverapps.Remove}, notBuilt...) {
		if len(serverapps.Steps[k]) == 0 {
			t.Errorf("%s has no steps", k)
		}
	}
}

type opened struct {
	*apitest.Env
	owner, token string
}

func openAPI(t *testing.T) opened {
	t.Helper()
	e := apitest.New(t)
	serverapps.Register(e.API, &fakeService{}, func(context.Context) bool { return true }, func(context.Context) error { return nil })
	e.Start()
	_, token, err := e.Auth.CreateAPIToken(t.Context(), "Claude", []string{"server.*"})
	if err != nil {
		t.Fatal(err)
	}
	return opened{e, e.Owner(), token}
}

func (e opened) is(t *testing.T, as, method, path, body string, want int, says string, there bool) {
	t.Helper()
	e.Token = as
	if code, b := e.Do(method, path, body); code != want || strings.Contains(b, says) != there {
		t.Errorf("%s %s: %d %s", method, path, code, b)
	}
}
