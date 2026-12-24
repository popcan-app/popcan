package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
)

// silent starts sessions that take every request and never answer.
type silent struct{ starts atomic.Int32 }

type mute struct {
	io.Reader
	w *io.PipeWriter
}

func (m mute) Write(b []byte) (int, error) { return len(b), nil }
func (m mute) Close() error                { return m.w.Close() }

func (s *silent) Start(context.Context) (Conn, error) {
	s.starts.Add(1)
	r, w := io.Pipe()
	return mute{r, w}, nil
}

func TestLintIsBounded(t *testing.T) {
	t.Parallel()
	lint := func(ctx context.Context, h *Host, n int) ([]scripthost.Problem, time.Duration) {
		files := scripthost.Files{}
		for i := range n {
			files[fmt.Sprintf("f%02d.ts", i)] = "const a = 1"
		}
		start := time.Now()
		return h.Lint(ctx, files), time.Since(start)
	}
	synctest.Test(t, func(t *testing.T) {
		ps, d := lint(t.Context(), New(&silent{}), 1)
		if d != 2*MaxLintFile || len(ps) != 1 || ps[0].File != "f00.ts" || ps[0].Severity != scripthost.SeverityError || !strings.Contains(ps[0].Message, "too long") {
			t.Errorf("one file: %v %+v", d, ps)
		}

		s := &silent{}
		ps, d = lint(t.Context(), New(s), 21)
		if d > MaxLint || s.starts.Load() != int32(MaxLint/MaxLintFile) || len(ps) == 0 || !strings.Contains(ps[len(ps)-1].Message, "were not checked") {
			t.Errorf("one skill: %v in %d sessions %+v", d, s.starts.Load(), ps)
		}

		const soon = 300 * time.Millisecond
		ctx, cancel := context.WithTimeout(t.Context(), soon)
		defer cancel()
		s = &silent{}
		if _, d = lint(ctx, New(s), 21); d != soon || s.starts.Load() != 1 {
			t.Errorf("a cancelled check went on for %v in %d sessions", d, s.starts.Load())
		}

		h := New(&silent{})
		for range MaxChecks {
			go func() { _, _ = h.Checks(t.Context(), scripthost.Files{}) }()
		}
		synctest.Wait()
		ctx, cancel = context.WithTimeout(t.Context(), soon)
		defer cancel()
		if _, d = lint(ctx, h, 1); d != soon {
			t.Errorf("a cancelled check waited %v for its turn", d)
		}
		time.Sleep(MaxLint)
	})
}

func TestLintSaysWhyNothingWasChecked(t *testing.T) {
	t.Parallel()
	h := New(starterFunc(func() (Conn, error) { return nil, errStarting }))
	ps := h.Lint(t.Context(), scripthost.Files{"a.ts": "", "b.ts": ""})
	if len(ps) != 1 || ps[0].File != "a.ts" || !strings.Contains(ps[0].Message, "still starting") || !errors.Is(errStarting, scripthost.ErrUnavailable) {
		t.Fatalf("%+v", ps)
	}
}

type starterFunc func() (Conn, error)

func (f starterFunc) Start(context.Context) (Conn, error) { return f() }
