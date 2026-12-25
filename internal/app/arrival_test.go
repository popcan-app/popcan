package app

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
)

func TestABackupOfAnotherServerEndsWithTheFirstOwner(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	tok, err := d.a.Auth.NewSetupToken(t.Context(), auth.PurposeSetup, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	const at = "http://panel.example"
	head := map[string]string{"Origin": at}
	ask := func(token string) int {
		res := d.ask(http.MethodPost, at+"/api/v1/session/setup/restore/upload", `{"token":"`+token+`","name":"a.popcan","size":5000}`, head)
		_ = res.Body.Close()
		return res.StatusCode
	}
	came := filepath.Join(d.a.Config.DataDir, "backups", "arrival")
	if code := ask("pcu_guess"); code != http.StatusBadRequest {
		t.Fatal(code)
	}
	if _, err := os.Stat(came); err == nil {
		t.Fatal("a guess began an upload")
	}
	if code := ask(tok); code != http.StatusOK {
		t.Fatal(code)
	}
	if _, err := os.Stat(came); err != nil {
		t.Fatal(err)
	}
	_ = d.setUp(at, head).Body.Close()
	if _, err := os.Stat(came); err == nil {
		t.Fatal("what came for a server without an owner is still there")
	}
	if code := ask(tok); code != http.StatusBadRequest {
		t.Fatal(code)
	}
	if owner, address := d.a.aboutServer(t.Context()); owner != "Me" || address != at {
		t.Fatal(owner, address)
	}
}
