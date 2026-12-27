package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/service"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store"
)

func TestEveryOperationOfMachinesIsOff(t *testing.T) {
	t.Parallel()
	a, err := Build(t.Context(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	owner := apitest.SetUp(t, a.Store)
	var seen []string
	for path, item := range a.API.API.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{
			http.MethodGet: item.Get, http.MethodPost: item.Post, http.MethodPut: item.Put, http.MethodPatch: item.Patch, http.MethodDelete: item.Delete,
		} {
			if op == nil || !slices.Contains(op.Tags, "Servers") {
				continue
			}
			seen = append(seen, op.OperationID)
			r := httptest.NewRequest(method, "http://localhost"+pathParam.ReplaceAllString(path, "1"), strings.NewReader("{}"))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set(api.CSRFHeader, "1")
			r.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: owner})
			w := httptest.NewRecorder()
			a.Handler().ServeHTTP(w, r)
			if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"code":"off"`) {
				t.Errorf("%s: %d %s", op.OperationID, w.Code, w.Body)
			}
		}
	}
	slices.Sort(seen)
	want := []string{
		"machines-check", "machines-code-create", "machines-code-drop", "machines-code-get", "machines-exit-put", "machines-get", "machines-hello", "machines-list",
		"machines-remove", "machines-rename", "machines-update", "machines-uses",
		"main-aside", "main-move", "main-move-back", "main-move-clear", "main-move-start", "main-move-stop", "main-taking", "main-taking-answer", "main-taking-app", "main-taking-bring", "main-taking-leave", "main-taking-start",
		"phone-delete", "phone-logins", "phone-logins-put", "phone-move", "phone-move-apps", "phone-move-back", "phone-move-discard", "phone-move-off", "phone-move-start", "phone-move-stop", "phone-move-take", "phone-place", "phone-place-put",
	}
	if !slices.Equal(seen, want) {
		t.Errorf("the operations are %s", strings.Join(seen, ", "))
	}
}

func TestTheMachinesThroughTheDoor(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := Build(t.Context(), config.Config{DataDir: dir, Listen: "127.0.0.1:0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	owner := apitest.SetUp(t, a.Store)
	do := func(method, host, path, session string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://"+host+path, strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(api.CSRFHeader, "1")
		if session != "" {
			r.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: session})
		}
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		return w
	}
	if w := do(http.MethodGet, "panel.example.com", wire.LinkPath, ""); w.Code != http.StatusNotFound {
		t.Errorf("the tunnel is there while the switch is off: %d", w.Code)
	}
	if _, err := os.Stat(filepath.Join(dir, "machine")); !errors.Is(err, os.ErrNotExist) {
		t.Error("files of the tunnel while the switch is off")
	}
	ctx := t.Context()
	if err := errors.Join(a.Settings.Set(ctx, "server.origin", "http://panel.example.com"), a.Settings.Set(ctx, machines.Setting, "true")); err != nil {
		t.Fatal(err)
	}
	if w := do(http.MethodGet, "panel.example.com", wire.HelloPath, ""); w.Code != http.StatusNotFound {
		t.Errorf("hello without a code: %d %s", w.Code, w.Body)
	}
	w := do(http.MethodPost, "panel.example.com", "/api/v1/machine-codes", owner)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "popcan-join http://panel.example.com PCJ1-") {
		t.Fatal(w.Code, w.Body)
	}
	var h wire.Hello
	if err := wire.Decode(do(http.MethodGet, "panel.example.com", wire.HelloPath, "").Body, wire.MaxMessage, &h); err != nil || !slices.Contains(h.UDP, "panel.example.com:20001") {
		t.Errorf("%+v %v", h, err)
	}
	// It is the handler of the tunnel that answers, without a session, and not the panel's page.
	if w := do(http.MethodGet, "panel.example.com", wire.LinkPath, ""); w.Code == http.StatusOK || w.Code == http.StatusUnauthorized || strings.Contains(w.Body.String(), "<html") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	srv := httptest.NewServer(a.Handler())
	defer srv.Close()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		c, _, err := websocket.Dial(ctx, srv.URL+wire.LinkPath, nil)
		if err == nil {
			_ = c.CloseNow()
			break
		}
		if time.Now().After(end) {
			t.Fatal(err)
		}
	}
	if w := do(http.MethodGet, "panel.example.com", "/api/v1/machines", owner); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"main":true`) {
		t.Error(w.Code, w.Body)
	}
}

func TestTheOwnersAnswerAboutALoginComesBack(t *testing.T) {
	t.Parallel()
	for _, l := range []service.Login{{Machine: "m_1", Entry: "e_1", Target: "example.com"}, {Machine: "m_1", Entry: "e_1", Target: "a:b"}} {
		if got, ok := loginOf(loginAsker + l.Machine + ":" + l.Entry + ":" + l.Target); !ok || got != l {
			t.Errorf("%+v", got)
		}
	}
	for _, other := range []string{"agent:x", loginAsker + "m_1", ""} {
		if _, ok := loginOf(other); ok {
			t.Error(other)
		}
	}
}
