package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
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

// TestAServerMovesOverHTTP makes a file on one server and brings it in on another, with the real program for backups.
func TestAServerMovesOverHTTP(t *testing.T) {
	t.Parallel()
	phones := t.TempDir()
	volumes := map[string]string{"old-data": filepath.Join(phones, "old"), "new-data": filepath.Join(phones, "new"), "volume": filepath.Join(phones, "volume")}
	files := map[string]string{}
	for name, dir := range volumes {
		files[name] = filepath.Join(dir, engine.VolumeFolder, "x")
		if err := errors.Join(os.MkdirAll(filepath.Dir(files[name]), 0o700), os.WriteFile(files[name], []byte(name), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	program := restic.New(enginetest.Local{Program: enginetest.Program(t, restic.Version), Cache: t.TempDir(), Volumes: volumes})
	start := func(dir string) *door {
		t.Helper()
		if _, err := backup.ApplyPending(dir); err != nil {
			t.Fatal(err)
		}
		a, err := Build(t.Context(), config.Config{DataDir: dir, Listen: ":0"}, filepath.Join(dir, "popcan.db"), store.NopLogger(), WithBackupEngine(program))
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Surfaces.Own.EnsureKey(t.Context()); err != nil {
			t.Fatal(err)
		}
		return &door{t: t, a: a, h: a.Handler()}
	}
	const old, fresh = "https://old.example", "https://new.example"
	call := func(d *door, method, address, body string, head map[string]string, cookies ...*http.Cookie) []byte {
		t.Helper()
		res := d.ask(method, address, body, head, cookies...)
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode/100 != 2 {
			t.Fatalf("%s %s: %d %s %v", method, address, res.StatusCode, b[:min(len(b), 300)], err)
		}
		return b
	}
	read := func(b []byte, into any) {
		t.Helper()
		if err := json.Unmarshal(b, into); err != nil {
			t.Fatal(err)
		}
	}

	from := start(t.TempDir())
	defer func() { _ = from.a.Close() }()
	head := map[string]string{"Origin": old, "X-Popcan": "1", "X-Forwarded-Proto": "https"}
	cookies := from.setUp(old, head).Cookies()
	var key struct{ Key string }
	read(call(from, http.MethodPost, old+"/api/v1/backups-key/reveal", "{}", head, cookies...), &key)
	from.a.Surfaces.Own.SetPhone(&movedPhone{volume: "old-data", files: files})
	call(from, http.MethodPost, old+"/api/v1/backups", "", head, cookies...)
	from.a.Surfaces.Backups.Wait()
	call(from, http.MethodPost, old+"/api/v1/backups-move", `{"phone":true}`, head, cookies...)
	from.a.Surfaces.Backups.Wait()
	var move backup.BackupMove
	read(call(from, http.MethodGet, old+"/api/v1/backups-move", "", head, cookies...), &move)
	if move.State != "ready" || !slices.Equal(move.Things, []string{"popcan", "phone"}) {
		t.Fatalf("%+v", move)
	}
	file := call(from, http.MethodGet, old+"/api/v1/backups-move/"+move.ID+"/file", "", head, cookies...)

	dir := t.TempDir()
	to := start(dir)
	defer func() { _ = to.a.Close() }()
	tok, err := to.a.Auth.NewSetupToken(t.Context(), auth.PurposeSetup, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	head = map[string]string{"Origin": fresh, "X-Popcan": "1", "X-Forwarded-Proto": "https", backup.TokenHeader: tok}
	const path = fresh + "/api/v1/session/setup/restore"
	step := func(name, more, want string) backup.BackupArrival {
		t.Helper()
		call(to, http.MethodPost, path+name, `{"token":"`+tok+`"`+more+`}`, head)
		to.a.Surfaces.Backups.Wait()
		var x backup.BackupArrival
		read(call(to, http.MethodPost, path, `{"token":"`+tok+`"}`, head), &x)
		if x.State != want {
			t.Fatalf("%s: %+v", name, x)
		}
		return x
	}
	step("/upload", `,"name":"`+move.Name+`","size":`+strconv.Itoa(len(file)), "none")
	half := len(file) / 2
	call(to, http.MethodPut, path+"/upload?from=0", string(file[:half]), head)
	call(to, http.MethodPut, path+"/upload?from="+strconv.Itoa(half), string(file[half:]), head)
	to.a.Surfaces.Backups.Wait()
	found := step("/key", `,"key":"`+key.Key+`"`, "found").Found
	if len(found) != 1 || found[0].ID != move.Backup {
		t.Fatalf("%+v", found)
	}
	var facts backup.BackupLeftFacts
	read(call(to, http.MethodPost, path+"/show", `{"token":"`+tok+`","id":"`+move.Backup+`"}`, head), &facts)
	if facts.Owner != "Me" || facts.Address != old || facts.Phone == nil {
		t.Fatalf("%+v", facts)
	}
	step("/start", `,"phone":true,"id":"`+move.Backup+`"`, "ready")
	if err := to.a.Close(); err != nil {
		t.Fatal(err)
	}

	to = start(dir)
	to.a.Surfaces.Own.SetPhone(&movedPhone{volume: "new-data", files: files})
	running, end := context.WithCancel(t.Context())
	defer end()
	go to.a.Surfaces.Own.Run(running, 20*time.Millisecond)
	for late := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		st := to.a.Surfaces.Own.PhoneStatus(t.Context())
		if st.LastRestore != nil && !st.Arriving {
			if b, err := os.ReadFile(files["new-data"]); err != nil || string(b) != "old-data" || st.LastRestore.Error != "" {
				t.Fatalf("%+v %q %v", st.LastRestore, b, err)
			}
			break
		}
		if time.Now().After(late) {
			t.Fatalf("the phone did not come: %+v", st)
		}
	}
	for _, at := range []string{fresh, old} {
		call(to, http.MethodPost, at+"/api/v1/session/password", `{"password":"`+hostsPassword+`"}`, map[string]string{"Origin": at})
	}
	res := to.ask(http.MethodPost, path, `{"token":"`+tok+`"}`, head)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatal(res.StatusCode)
	}
}

// movedPhone is a phone whose data is one file in a folder that stands for its volume.
type movedPhone struct {
	backup.Phone
	volume string
	files  map[string]string
}

func (p *movedPhone) Size(context.Context) (int64, error) { return 8, nil }
func (p *movedPhone) Make(context.Context) error          { return nil }
func (p *movedPhone) Read(_ context.Context, f func(backup.PhoneData) error) error {
	return f(backup.PhoneData{Volume: p.volume})
}

func (p *movedPhone) Empty(context.Context, string, *uint32) (ref, volume string, err error) {
	return "volume", "volume", os.Remove(p.files["volume"])
}

func (p *movedPhone) Restore(_ context.Context, _ string, first func(backup.PhoneData) error) error {
	if first != nil {
		if err := first(backup.PhoneData{Volume: p.volume}); err != nil {
			return err
		}
	}
	b, err := os.ReadFile(p.files["volume"])
	return errors.Join(err, os.WriteFile(p.files[p.volume], b, 0o600))
}
func (p *movedPhone) Drop(context.Context, string) error { return nil }
func (p *movedPhone) Volumes(context.Context) ([]backup.PhoneVolume, error) {
	return nil, nil
}
