package devicesapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/appupdates"
)

type fakeUpdates struct {
	mu   sync.Mutex
	body []byte
	hash string
	done []string
}

func (f *fakeUpdates) Open(_ context.Context, device, pkg string) (appupdates.Update, io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if pkg != "com.example.notes" {
		return appupdates.Update{}, nil, appupdates.ErrNotFound
	}
	u := appupdates.Update{Device: device, Package: pkg, Version: appupdates.Version{Package: pkg, VersionCode: 200, SHA256: f.hash, Size: int64(len(f.body))}}
	return u, io.NopCloser(bytes.NewReader(f.body)), nil
}

func (f *fakeUpdates) Done(device, pkg string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.done = append(f.done, device+"/"+pkg)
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
	e.json(http.MethodPost, "/api/v1/devices/"+id+"/apps/com.example.notes/update", "", http.StatusOK, &r)
	up.mu.Lock()
	n := len(up.done)
	up.mu.Unlock()
	if !r.Installed || n != 1 {
		t.Fatalf("%+v %v", r, up.done)
	}
	e.json(http.MethodPost, "/api/v1/devices/"+id+"/apps/com.example.other/update", "", http.StatusNotFound, nil)

	up.mu.Lock()
	up.hash = hex.EncodeToString(make([]byte, 32))
	up.mu.Unlock()
	e.json(http.MethodPost, "/api/v1/devices/"+id+"/apps/com.example.notes/update", "", http.StatusBadGateway, nil)
	if len(up.done) != 1 || !slices.Contains(e.p.Device(id).Calls(), "packages.discard") {
		t.Fatalf("tampered update kept: %v %v", up.done, e.p.Device(id).Calls())
	}
}
