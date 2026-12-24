package devicesapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestBackupBeforeUpdates(t *testing.T) {
	t.Parallel()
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
	e.running()
	e.json(http.MethodPost, "/api/v1/device/image/update", "", http.StatusOK, nil)
	mu.Lock()
	got := slices.Clone(calls)
	fail = true
	mu.Unlock()
	if !slices.Equal(got, []string{"image"}) {
		t.Fatalf("%v", got)
	}
	e.json(http.MethodPost, "/api/v1/device/image/update", "", http.StatusConflict, nil)
}

func TestAppsInstallOnlyThroughTheirJobs(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.running()
	for _, id := range []string{"popcan-apk-file_a", "a"} {
		if code, body := e.Do(http.MethodPut, "/api/v1/device/packages/uploads/"+id+"?name=a.apk", "abc"); code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
			t.Fatal(code, body)
		}
		if code, body := e.Do(http.MethodPost, "/api/v1/device/packages", `{"uploads":["`+id+`"]}`); code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
			t.Fatal(code, body)
		}
	}
}
