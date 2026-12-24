package devicesapi

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
)

type fakeForwarding struct {
	mu  sync.Mutex
	off map[string]bool
}

func (f *fakeForwarding) AppForwarding(_ context.Context, pkg string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.off[pkg], nil
}

func (f *fakeForwarding) SetAppForwarding(_ context.Context, pkg, _ string, on bool) error {
	if pkg == "" {
		return errors.New("empty")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.off[pkg] = !on
	return nil
}

func TestAppPolicy(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.running()
	base := "/api/v1/device/apps/com.example.notes/policy"
	var p AppPolicy
	e.json(http.MethodGet, base, "", http.StatusOK, &p)
	if !p.Agents || !p.Forward {
		t.Fatalf("%+v", p)
	}
	e.json(http.MethodPatch, base, `{"agents":false}`, http.StatusOK, &p)
	if p.Agents || !p.Forward {
		t.Fatalf("%+v", p)
	}
	e.json(http.MethodPatch, base, `{"forward":false,"label":"Notes"}`, http.StatusOK, &p)
	if p.Agents || p.Forward {
		t.Fatalf("%+v", p)
	}
	var prof AppPolicy
	e.json(http.MethodGet, "/api/v1/device/apps/com.example.notes@10/policy", "", http.StatusOK, &prof)
	if prof.Agents || prof.Forward {
		t.Fatalf("profile did not inherit base agents/forward: %+v", prof)
	}
	e.json(http.MethodPatch, "/api/v1/device/apps/com.example.notes@10/policy", `{"agents":true}`, http.StatusOK, &prof)
	if !prof.Agents || prof.Forward {
		t.Fatalf("profile override failed: %+v", prof)
	}
	var other AppPolicy
	e.json(http.MethodGet, "/api/v1/device/apps/com.example.other/policy", "", http.StatusOK, &other)
	if !other.Agents {
		t.Fatalf("rule leaked: %+v", other)
	}
	e.json(http.MethodPatch, base, `{"agents":true,"forward":true}`, http.StatusOK, &p)
	if !p.Agents || !p.Forward {
		t.Fatalf("%+v", p)
	}
	if code, _ := e.Do(http.MethodPatch, "/api/v1/device/apps/..%2Fx/policy", `{"agents":false}`); code < 400 || code >= 500 {
		t.Fatalf("bad package %d", code)
	}
	if code, _ := e.Do(http.MethodPatch, "/api/v1/device/apps/com.example.notes@1000/policy", `{"agents":false}`); code != http.StatusUnprocessableEntity {
		t.Fatalf("bad profile user %d", code)
	}
}
