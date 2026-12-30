package objectsapi_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/objectsapi"
)

type some struct {
	objects.StorageService
	objects.FileService
	err error
}

func (s *some) Page(context.Context) (objects.StoragesPage, error) {
	return objects.StoragesPage{Storages: []objects.StorageCard{{ID: "sto_a", Name: "Attic", Address: "https://s3.example.com", AccessKey: "AK", Only: "one"}}}, s.err
}

func (*some) Open(_ context.Context, _, _ string, _ bool) (io.ReadCloser, objects.Object, error) {
	return io.NopCloser(strings.NewReader("<b>hi")), objects.Object{Size: 5, Type: "text/html"}, nil
}

func TestTheRightsOfStorages(t *testing.T) {
	e, svc := apitest.New(t), &some{}
	on, recent := false, error(nil)
	objectsapi.Register(e.API, objects.Services{Storages: svc, Files: svc}, func(context.Context) bool { return on }, func(context.Context) error { return recent })
	e.Start()
	owner := e.Owner()
	_, token, err := e.Auth.CreateAPIToken(t.Context(), "Claude", []string{"server.*"})
	if err != nil {
		t.Fatal(err)
	}
	do := func(as, method, path, body string, want int, says string) string {
		t.Helper()
		e.Token = as
		code, b := e.Do(method, "/api/v1"+path, body)
		if code != want || !strings.Contains(b, says) {
			t.Errorf("%s %s: %d %s, want %d %s", method, path, code, b, want, says)
		}
		return b
	}
	do(owner, http.MethodGet, "/storages", "", http.StatusConflict, `"code":"off"`)
	on = true
	do(owner, http.MethodGet, "/storages", "", http.StatusOK, "s3.example.com")
	if b := do(token, http.MethodGet, "/storages", "", http.StatusOK, "Attic"); strings.Contains(b, "example.com") || strings.Contains(b, "AK") || strings.Contains(b, `"only"`) {
		t.Error(b)
	}
	do(token, http.MethodGet, "/buckets", "", http.StatusNotImplemented, `"code":"not-built"`)
	calls := []struct{ method, path, body string }{
		{http.MethodGet, "/buckets/b", ""},
		{http.MethodPatch, "/buckets/b", `{"backup":true}`},
		{http.MethodDelete, "/buckets/b", ""},
		{http.MethodGet, "/buckets/b/move", ""},
		{http.MethodPost, "/buckets/b/move/look", `{"to":"sto_a"}`},
		{http.MethodPost, "/buckets/b/move/start", `{"move":"mov_a"}`},
		{http.MethodPost, "/buckets/b/move/pause", `{"paused":true}`},
		{http.MethodPost, "/buckets/b/move/now", ""},
		{http.MethodPost, "/buckets/b/move/stop", ""},
		{http.MethodGet, "/buckets/b/move/back", ""},
		{http.MethodGet, "/buckets/b/move/back/list", ""},
		{http.MethodPost, "/buckets/b/move/back", `{"lossy":true}`},
		{http.MethodPost, "/buckets/b/move/clean", `{"move":"mov_a","remove":true}`},
	}
	for _, c := range calls {
		do(token, c.method, c.path, c.body, http.StatusForbidden, "")
		do(owner, c.method, c.path, c.body, http.StatusNotImplemented, `"code":"not-built"`)
	}
	do(token, http.MethodGet, "/buckets/b/files/content?name=a.html", "", http.StatusForbidden, "")
	do(owner, http.MethodGet, "/buckets/b/files/content?name=a.html", "", http.StatusOK, "<b>hi")
	recent = huma.NewError(http.StatusPreconditionRequired, "sign in again")
	do(owner, http.MethodDelete, "/buckets/b", "", http.StatusPreconditionRequired, "")
	do(owner, http.MethodDelete, "/storages/sto_a", "", http.StatusPreconditionRequired, "")
	do(owner, http.MethodPatch, "/storages/sto_a", `{"try":"try_a"}`, http.StatusPreconditionRequired, "")
	do(owner, http.MethodPost, "/buckets/b/move/back", `{"lossy":true}`, http.StatusPreconditionRequired, "")
	for err, want := range map[error]string{
		objects.ErrExists: "exists", objects.ErrChanged: "changed", objects.ErrInUse: "in-use", objects.ErrState: "state", objects.ErrClosed: "closed",
		objects.ErrFull: "full", objects.ErrDenied: "refused", objects.ErrClock: "clock", objects.ErrUnclear: "unclear", objects.ErrAway: "away",
		objects.ErrSlow: "slow", objects.ErrStorage: "storage", objects.ErrUnsupported: "unsupported",
	} {
		svc.err = err
		if b := do(owner, http.MethodGet, "/storages", "", codeOf(want), `"code":"`+want+`"`); strings.Contains(b, "objects:") {
			t.Error(b)
		}
	}
}

func codeOf(code string) int {
	switch code {
	case "unclear", "away", "slow":
		return http.StatusServiceUnavailable
	case "storage":
		return http.StatusBadGateway
	}
	return http.StatusConflict
}
