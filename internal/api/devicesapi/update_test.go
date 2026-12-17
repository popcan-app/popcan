package devicesapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/appupdates"
)

type fakeUpdates struct {
	mu   sync.Mutex
	body []byte
	hash string
	done []string
}

func (f *fakeUpdates) Open(_ context.Context, pkg string) (appupdates.Update, io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if pkg != "com.example.notes" {
		return appupdates.Update{}, nil, appupdates.ErrNotFound
	}
	u := appupdates.Update{Package: pkg, Version: appupdates.Version{Package: pkg, VersionCode: 200, SHA256: f.hash, Size: int64(len(f.body))}}
	return u, io.NopCloser(bytes.NewReader(f.body)), nil
}

func (f *fakeUpdates) Find(pkg string) (appupdates.Update, bool) {
	return appupdates.Update{Package: pkg}, pkg == "com.example.notes"
}

func (f *fakeUpdates) Done(pkg string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.done = append(f.done, pkg)
}

func TestAppUpdate(t *testing.T) {
	e := newEnv(t)
	body := bytes.Repeat([]byte{7}, 2048)
	h := sha256.Sum256(body)
	up, _ := e.h.updates.(*fakeUpdates)
	up.mu.Lock()
	up.body, up.hash = body, hex.EncodeToString(h[:])
	up.mu.Unlock()
	id := e.running()
	var r InstallResult
	e.json(http.MethodPost, "/api/v1/device/apps/com.example.notes/update", "", http.StatusOK, &r)
	up.mu.Lock()
	n := len(up.done)
	up.mu.Unlock()
	if !r.Installed || n != 1 {
		t.Fatalf("%+v %v", r, up.done)
	}
	e.json(http.MethodPost, "/api/v1/device/apps/com.example.other/update", "", http.StatusNotFound, nil)

	up.mu.Lock()
	up.hash = hex.EncodeToString(make([]byte, 32))
	up.mu.Unlock()
	e.json(http.MethodPost, "/api/v1/device/apps/com.example.notes/update", "", http.StatusBadGateway, nil)
	if len(up.done) != 1 || !slices.Contains(e.p.Device(id).Calls(), "packages.discard") {
		t.Fatalf("tampered update kept: %v %v", up.done, e.p.Device(id).Calls())
	}
}

func TestBackupBeforeUpdates(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	fail := false
	e := newEnvWith(t, Options{MaxStreams: 1, UpdateHealth: 5 * time.Second, BeforeUpdate: func(_ context.Context, what string) error {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, what)
		if fail {
			return errors.New("backup failed")
		}
		return nil
	}})
	body := bytes.Repeat([]byte{7}, 64)
	h := sha256.Sum256(body)
	up, _ := e.h.updates.(*fakeUpdates)
	up.mu.Lock()
	up.body, up.hash = body, hex.EncodeToString(h[:])
	up.mu.Unlock()
	id := e.running()
	e.json(http.MethodPost, "/api/v1/device/apps/com.example.other/update", "", http.StatusNotFound, nil)
	e.json(http.MethodPost, "/api/v1/device/apps/com.example.notes/update", "", http.StatusOK, nil)
	e.json(http.MethodPost, "/api/v1/device/image/update", "", http.StatusOK, nil)
	mu.Lock()
	got := slices.Clone(calls)
	fail = true
	mu.Unlock()
	if len(got) != 2 || got[0] != "app:com.example.notes" || got[1] != "image" {
		t.Fatalf("%v", got)
	}
	installs := slices.Index(e.p.Device(id).Calls(), "packages.install")
	e.json(http.MethodPost, "/api/v1/device/apps/com.example.notes/update", "", http.StatusConflict, nil)
	e.json(http.MethodPost, "/api/v1/device/image/update", "", http.StatusConflict, nil)
	if c := e.p.Device(id).Calls(); slices.Index(c[installs+1:], "packages.install") >= 0 {
		t.Fatal("updated although the backup failed")
	}
}

func TestPopcansOwnFilesAreOutOfReach(t *testing.T) {
	e := newEnv(t)
	e.running()
	if code, body := e.Do(http.MethodPut, "/api/v1/device/packages/uploads/popcan-apk-file_a?name=a.apk", "abc"); code != http.StatusBadRequest {
		t.Fatal(code, body)
	}
	if code, body := e.Do(http.MethodPost, "/api/v1/device/packages", `{"uploads":["popcan-apk-file_a"]}`); code != http.StatusUnprocessableEntity {
		t.Fatal(code, body)
	}
	e.h.claim = func(context.Context, string) (func(), error) { return nil, errors.New("busy") }
	if code, body := e.Do(http.MethodPost, "/api/v1/device/apps/com.example.notes/update", ""); code != http.StatusConflict {
		t.Fatal(code, body)
	}
}
