package docker

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

func TestASnapshotKnowsItsSizeWhenTheCopierTellsIt(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		said []byte
		code int
		hang bool
		want int64
	}{
		"told":                {said: slices.Concat(frame(2, "a warning"), frame(1, `{"dirs":3,"files":2,`), frame(1, `"bytes":4096}`+"\n")), want: 4096},
		"nothing":             {},
		"not a number":        {said: frame(1, `{"bytes":"many"}`)},
		"negative":            {said: frame(1, `{"bytes":-5}`)},
		"too long":            {said: frame(1, strings.Repeat(" ", 1<<20)+`{"bytes":4096}`)},
		"cut off":             {said: frame(1, `{"bytes":4096}`)[:12]},
		"no attach":           {code: http.StatusInternalServerError},
		"it never lets go":    {hang: true},
		"told, then it hangs": {said: frame(1, `{"bytes":4096}`), hang: true, want: 4096},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, _ := startFake(t)
			hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "/attach") {
					f.ServeHTTP(w, r)
					return
				}
				if c.code != 0 {
					w.WriteHeader(c.code)
					return
				}
				_, _ = w.Write(c.said)
				w.(http.Flusher).Flush()
				if c.hang {
					<-r.Context().Done()
				}
			}))
			t.Cleanup(hs.Close)
			p := provider(hs.URL, nil)
			if _, err := p.Create(t.Context(), devices.Spec{ID: "dsize", Name: "x", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
				t.Fatal(err)
			}
			began := time.Now()
			s, err := p.CreateSnapshot(t.Context(), "dsize", "v1", nil)
			if err != nil || s.Size != c.want {
				t.Fatalf("size %d, want %d: %v", s.Size, c.want, err)
			}
			if err := p.RestoreSnapshot(t.Context(), "dsize", s.ID); err != nil {
				t.Fatal(err)
			}
			if time.Since(began) > 20*time.Second {
				t.Fatal("it waited for the engine")
			}
		})
	}
}
