package sandbox_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/sandbox"
)

type echo struct{ got agenttools.ExecRequest }

func (e *echo) Exec(_ context.Context, req agenttools.ExecRequest) (agenttools.ExecResult, error) {
	e.got = req
	return agenttools.ExecResult{Stdout: strings.Repeat("x", sandbox.MaxOutput+10), Stderr: "\xff"}, nil
}

func TestRunner(t *testing.T) {
	on := true
	b := &echo{}
	r := sandbox.New(b, func(context.Context) bool { return on }, func() time.Time { return time.Unix(0, 0) })
	res, err := r.Exec(t.Context(), agenttools.ExecRequest{Argv: []string{"jq", "."}})
	if err != nil || !res.Truncated || len(res.Stdout) != sandbox.MaxOutput || res.Stderr != "�" || b.got.TimeoutMs != 30000 {
		t.Fatal(err, res.Truncated, len(res.Stdout))
	}
	cases := []struct {
		name string
		req  agenttools.ExecRequest
		err  error
	}{
		{"empty", agenttools.ExecRequest{}, agenttools.ErrInvalid},
		{"nul", agenttools.ExecRequest{Argv: []string{"a\x00"}}, agenttools.ErrInvalid},
		{"file escape", agenttools.ExecRequest{Argv: []string{"cat"}, Files: []agenttools.File{{Name: "../etc/x"}}}, agenttools.ErrInvalid},
		{"timeout", agenttools.ExecRequest{Argv: []string{"x"}, TimeoutMs: 999999}, agenttools.ErrInvalid},
		{"big file", agenttools.ExecRequest{Argv: []string{"x"}, Files: []agenttools.File{{Name: "a", Data: make([]byte, sandbox.MaxFileBytes+1)}}}, agenttools.ErrTooLarge},
	}
	for _, c := range cases {
		if _, err := r.Exec(t.Context(), c.req); !errors.Is(err, c.err) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	on = false
	if _, err := r.Exec(t.Context(), agenttools.ExecRequest{Argv: []string{"x"}}); !errors.Is(err, agenttools.ErrDenied) {
		t.Fatal(err)
	}
	if _, err := sandbox.New(nil, nil, time.Now).Exec(t.Context(), agenttools.ExecRequest{Argv: []string{"x"}}); !errors.Is(err, agenttools.ErrUnavailable) {
		t.Fatal(err)
	}
}

func FuzzValidate(f *testing.F) {
	f.Add("cat", "a.txt", 100)
	f.Fuzz(func(t *testing.T, arg, name string, timeout int) {
		_ = sandbox.Validate(agenttools.ExecRequest{Argv: []string{arg}, Files: []agenttools.File{{Name: name}}, TimeoutMs: timeout})
	})
}
