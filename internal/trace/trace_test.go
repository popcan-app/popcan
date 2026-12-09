package trace_test

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/trace"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func TestStore(t *testing.T) {
	e := apitest.New(t)
	clk := &clock{t: time.Unix(1_800_000_000, 0)}
	dir := t.TempDir()
	st := trace.New(e.Store.Q, dir, clk.now)
	ctx := t.Context()
	for _, tc := range []struct {
		name, work, kind string
		data             any
		blob             []byte
		err              error
	}{
		{"plain", "wk_a", "action", map[string]string{"op": "tap"}, nil, nil},
		{"with blob", "wk_a", "observe", map[string]int{"n": 1}, []byte("png"), nil},
		{"path traversal", "wk_../x", "action", nil, nil, trace.ErrInvalid},
		{"no kind", "wk_a", "", nil, nil, trace.ErrInvalid},
		{"oversized data is dropped, not failed", "wk_b", "log", strings.Repeat("x", trace.MaxDataBytes), nil, nil},
		{"blob over the trace cap is not kept", "wk_b", "observe", nil, make([]byte, trace.MaxTraceBytes+1), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := st.Add(ctx, tc.work, tc.kind, tc.data, tc.blob); !errors.Is(err, tc.err) {
				t.Fatal(err)
			}
		})
	}
	recs, err := st.Records(ctx, "wk_a", 0, 0)
	if err != nil || len(recs) != 2 || recs[0].Kind != "action" || !recs[1].Blob {
		t.Fatalf("%v %+v", err, recs)
	}
	b, err := st.Blob(ctx, "wk_a", recs[1].ID)
	if err != nil || !bytes.Equal(b, []byte("png")) {
		t.Fatal(err)
	}
	if _, err := st.Blob(ctx, "wk_a", recs[0].ID); !errors.Is(err, trace.ErrNotFound) {
		t.Fatal(err)
	}
	bs, _ := st.Records(ctx, "wk_b", 0, 0)
	if len(bs) != 2 || string(bs[0].Data) != `{"dropped":true}` || bs[1].Blob {
		t.Fatalf("%+v", bs)
	}
	if after, _ := st.Records(ctx, "wk_a", recs[0].ID, 0); len(after) != 1 {
		t.Fatal("after")
	}

	clk.t = clk.t.Add(8 * 24 * time.Hour)
	_ = st.Add(ctx, "wk_c", "action", nil, make([]byte, 1000))
	if err := st.Prune(ctx, trace.Limits{}); err != nil {
		t.Fatal(err)
	}
	l, _ := st.List(ctx, 0)
	if len(l) != 1 || l[0].Work != "wk_c" {
		t.Fatalf("seven-day retention: %+v", l)
	}
	if _, err := os.Stat(filepath.Join(dir, "wk_a")); !os.IsNotExist(err) {
		t.Fatal("blobs of a pruned trace stay on disk")
	}
	clk.t = clk.t.Add(time.Minute)
	_ = st.Add(ctx, "wk_d", "action", nil, make([]byte, 1000))
	if err := st.Prune(ctx, trace.Limits{Keep: time.Hour, MaxBytes: 1500}); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.List(ctx, 0); len(l) != 1 || l[0].Work != "wk_d" {
		t.Fatalf("size cap drops the oldest: %+v", l)
	}
}

func TestAPIOwnerOnly(t *testing.T) {
	e := apitest.New(t)
	st := trace.New(e.Store.Q, t.TempDir(), time.Now)
	trace.Register(e.API, st)
	e.Start()
	_ = st.Add(t.Context(), "wk_a", "action", map[string]string{"op": "tap"}, []byte("raw"))
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"skills.read", "skills.write"})
	e.Token = tok
	for _, p := range []string{"/api/v1/traces", "/api/v1/traces/wk_a"} {
		if code, _ := e.Do(http.MethodGet, p, ""); code != http.StatusForbidden {
			t.Fatalf("token read %s: %d", p, code)
		}
	}
	if code, _ := e.Do(http.MethodDelete, "/api/v1/traces/wk_a", ""); code != http.StatusForbidden {
		t.Fatalf("token delete: %d", code)
	}
	e.Owner()
	code, body := e.Do(http.MethodGet, "/api/v1/traces/wk_a", "")
	if code != http.StatusOK || !strings.Contains(body, `"op":"tap"`) {
		t.Fatal(code, body)
	}
	if code, body := e.Do(http.MethodGet, "/api/v1/traces/wk_a/records/1/blob", ""); code != http.StatusOK || body != "raw" {
		t.Fatal(code, body)
	}
	if code, _ := e.Do(http.MethodGet, "/api/v1/traces/wk_..%2Fetc", ""); code != http.StatusBadRequest && code != http.StatusNotFound {
		t.Fatal(code)
	}
	if code, _ := e.Do(http.MethodDelete, "/api/v1/traces/wk_a", ""); code != http.StatusNoContent && code != http.StatusOK {
		t.Fatal(code)
	}
	if _, body := e.Do(http.MethodGet, "/api/v1/traces", ""); body != "[]" && !strings.Contains(body, "[]") {
		t.Fatal(body)
	}
}
