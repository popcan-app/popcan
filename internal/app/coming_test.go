package app

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPhoneThatIsStillAwaitedDoesNotBeginEmpty(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	if err := e.a.Fleet.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(e.dir, "backups")
	if err := errors.Join(os.MkdirAll(dir, 0o700), os.WriteFile(filepath.Join(dir, "arriving.json"), []byte(`{"id":"bk_0000000000000000"}`), 0o600)); err != nil {
		t.Fatal(err)
	}
	const start, empty = "/api/v1/device/start", "/api/v1/backups-arriving/empty"
	if c, b := e.ask(e.owner, http.MethodPost, start, ""); c != http.StatusConflict || !strings.Contains(b, "begin with an empty phone") {
		t.Fatal(c, b)
	}
	if c, _ := e.ask(e.fullToken("backups.write"), http.MethodPost, empty, ""); c != http.StatusForbidden {
		t.Fatal("a program gives the phone up:", c)
	}
	if c, b := e.ask(e.owner, http.MethodPost, empty, ""); c != http.StatusNoContent {
		t.Fatal(c, b)
	}
	if c, b := e.ask(e.owner, http.MethodPost, start, ""); c != http.StatusOK {
		t.Fatal(c, b)
	}
}
