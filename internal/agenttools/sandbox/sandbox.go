package sandbox

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/scripthost"
)

const (
	MaxArgv       = 64
	MaxArgBytes   = 4096
	MaxFiles      = 32
	MaxFileBytes  = 8 << 20
	MaxTotalBytes = 32 << 20
	MaxTimeout    = 120 * time.Second
	MaxOutput     = 256 << 10
)

type Backend interface {
	Exec(ctx context.Context, req agenttools.ExecRequest) (agenttools.ExecResult, error)
}

type Runner struct {
	backend Backend
	enabled func(ctx context.Context) bool
	now     func() time.Time
}

func New(b Backend, enabled func(ctx context.Context) bool, now func() time.Time) *Runner {
	return &Runner{backend: b, enabled: enabled, now: now}
}

func Validate(req agenttools.ExecRequest) error {
	if len(req.Argv) == 0 || len(req.Argv) > MaxArgv {
		return fmt.Errorf("%w: argv", agenttools.ErrInvalid)
	}
	for _, a := range req.Argv {
		if len(a) > MaxArgBytes || strings.ContainsRune(a, 0) || !utf8.ValidString(a) {
			return fmt.Errorf("%w: argv", agenttools.ErrInvalid)
		}
	}
	if len(req.Files) > MaxFiles {
		return agenttools.ErrTooLarge
	}
	total := 0
	for _, f := range req.Files {
		if _, err := scripthost.CleanPath(f.Name); err != nil {
			return fmt.Errorf("%w: file name", agenttools.ErrInvalid)
		}
		if len(f.Data) > MaxFileBytes {
			return agenttools.ErrTooLarge
		}
		total += len(f.Data)
	}
	if total > MaxTotalBytes {
		return agenttools.ErrTooLarge
	}
	if req.TimeoutMs < 0 || time.Duration(req.TimeoutMs)*time.Millisecond > MaxTimeout {
		return fmt.Errorf("%w: timeout", agenttools.ErrInvalid)
	}
	return nil
}

func (r *Runner) Exec(ctx context.Context, req agenttools.ExecRequest) (agenttools.ExecResult, error) {
	if r == nil || r.backend == nil {
		return agenttools.ExecResult{}, agenttools.ErrUnavailable
	}
	if r.enabled != nil && !r.enabled(ctx) {
		return agenttools.ExecResult{}, fmt.Errorf("%w: sandbox is off", agenttools.ErrDenied)
	}
	if err := Validate(req); err != nil {
		return agenttools.ExecResult{}, err
	}
	if req.TimeoutMs == 0 {
		req.TimeoutMs = 30_000
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(req.TimeoutMs)*time.Millisecond)
	defer cancel()
	start := r.now()
	res, err := r.backend.Exec(ctx, req)
	if err != nil {
		return agenttools.ExecResult{}, err
	}
	res.Millis = r.now().Sub(start).Milliseconds()
	res.Stdout, res.Truncated = capText(res.Stdout, res.Truncated)
	res.Stderr, res.Truncated = capText(res.Stderr, res.Truncated)
	if len(res.Files) > MaxFiles {
		res.Files, res.Truncated = res.Files[:MaxFiles], true
	}
	return res, nil
}

func capText(s string, truncated bool) (string, bool) {
	if len(s) <= MaxOutput {
		return strings.ToValidUTF8(s, "�"), truncated
	}
	return strings.ToValidUTF8(s[:MaxOutput], ""), true
}
