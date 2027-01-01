// Package restic keeps backups with the program restic: it writes its commands and reads what it says.
package restic

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

// Version is the one this package was tried with.
const Version = "0.20.0"

const host = "popcan"

var (
	errSilent = errors.New("restic: said nothing for too long")
	errCache  = errors.New("restic: its cache cannot be read")
	errPartly = errors.New("restic: did a part of it")
)

// Engine is safe for concurrent use.
type Engine struct {
	runner engine.Runner
	// look is the limit of silence for calls that only look or change a key, quiet for all others.
	look, quiet time.Duration
}

var _ engine.Engine = (*Engine)(nil)

func New(r engine.Runner) *Engine {
	return &Engine{runner: r, look: 30 * time.Second, quiet: 10 * time.Minute}
}

// job is one run. A run without look says how far it is, and out takes what it answers instead of lines.
type job struct {
	engine.Command
	look bool
	away bool
	// reads is a run that is silent after its summary, while it compares what it wrote.
	reads bool
	out   io.Writer
	said  func(message)
	// why are the doors of the areas, which know better than the program what a cloud said.
	why []func() error
}

func text(words ...string) []engine.Word {
	out := make([]engine.Word, 0, len(words))
	for _, w := range words {
		out = append(out, engine.Text(w))
	}
	return out
}

func named(flag, path string) engine.Word { return engine.Word{Text: flag + "=", Path: path} }

// on prepares a run on an area. Only a run that takes no lock leaves write out.
func on(a engine.Area, write bool, words ...string) job {
	j := job{Area: a.Name, Env: []engine.Var{
		{Name: "TZ", Value: engine.Text("UTC")},
		{Name: "RESTIC_PROGRESS_FPS", Value: engine.Text("0.2")},
	}}
	j.reach(a, write, "--repo", engine.NameArea)
	j.secret("--password-file", engine.NameKey, a.Key)
	if a.Hint != "" {
		j.Args = append(j.Args, engine.Text("--key-hint="+a.Hint))
	}
	if !write {
		j.Args = append(j.Args, engine.Text("--no-lock"))
	} else if a.Reach.Pack > 0 {
		j.Args = append(j.Args, engine.Text("--pack-size="+strconv.Itoa(a.Reach.Pack)))
	}
	j.Args = append(j.Args, text(words...)...)
	return j
}

func (j *job) reach(a engine.Area, write bool, flag, name string) {
	if a.Reach.Folder != "" {
		j.Args = append(j.Args, named(flag, name))
		j.Mounts = append(j.Mounts, engine.Mount{Name: name, Folder: a.Reach.Folder, Write: write})
	} else {
		j.away = true
		j.Args = append(j.Args, engine.Text(flag+"="+a.Reach.URL))
	}
	if a.Reach.Why != nil {
		j.why = append(j.why, a.Reach.Why)
	}
	for _, o := range a.Reach.Options {
		j.Args = append(j.Args, engine.Word{Text: "--option=" + o.Text, Path: o.Path})
	}
	j.Env = append(j.Env, a.Reach.Env...)
	j.Files = append(j.Files, a.Reach.Files...)
	j.Ends = append(j.Ends, a.Reach.Ends...)
}

func (j *job) seen() error {
	for _, why := range j.why {
		if err := why(); err != nil {
			return err
		}
	}
	return nil
}

func (j *job) secret(flag, name string, s engine.Secret) {
	j.Args = append(j.Args, named(flag, name))
	j.Files = append(j.Files, engine.File{Name: name, Data: s})
}

// from adds the area that is only read.
func (j *job) from(a engine.Area) {
	j.reach(a, false, "--from-repo", engine.NameFrom)
	j.secret("--from-password-file", engine.NameFromKey, a.Key)
	if a.Hint != "" {
		j.Args = append(j.Args, engine.Text("--from-key-hint="+a.Hint))
	}
}

func cut(ctx context.Context) error {
	return fmt.Errorf("%w: %w", engine.ErrInterrupted, context.Cause(ctx))
}

// run repeats a run once without the cache when it ended over that: a power cut leaves empty files there.
func (e *Engine) run(ctx context.Context, j job) error {
	err := e.once(ctx, j)
	if !errors.Is(err, errCache) {
		return err
	}
	j.Args = append([]engine.Word{engine.Text("--no-cache")}, j.Args...)
	if err = e.once(ctx, j); errors.Is(err, errCache) {
		return engine.ErrFailed
	}
	return err
}

func (e *Engine) once(ctx context.Context, j job) error {
	if ctx.Err() != nil {
		return cut(ctx)
	}
	limited, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	limit := e.quiet
	if j.look {
		limit = e.look
	}
	h := &heard{said: j.said, reads: j.reads, far: engine.Progress{Files: -1}, limit: limit, timer: time.AfterFunc(limit, func() { cancel(errSilent) })}
	defer h.timer.Stop()
	out, faults := &lines{take: h.line}, &lines{take: h.fault}
	j.Out, j.Err = out, faults
	if j.out != nil {
		j.Out = awake{j.out, h}
	}
	code, err := e.runner.Run(limited, j.Command)
	out.end()
	faults.end()
	switch {
	case err == nil && code == 0:
		return nil
	case ctx.Err() != nil:
		return cut(ctx)
	case j.seen() != nil:
		return j.seen()
	case errors.Is(context.Cause(limited), errSilent):
		if why := h.why(); errors.Is(why, engine.ErrRefused) || errors.Is(why, engine.ErrHostKey) || errors.Is(why, engine.ErrNoSpace) {
			return why
		}
		if j.away {
			return engine.ErrPlaceGone
		}
		return fmt.Errorf("%w: %w", engine.ErrInterrupted, errSilent)
	case err != nil:
		for _, is := range []error{engine.ErrCannotRun, engine.ErrPlaceGone, engine.ErrInterrupted, engine.ErrMemory, engine.ErrTooLarge, engine.ErrInvalid} {
			if errors.Is(err, is) {
				return is
			}
		}
		return engine.ErrFailed
	}
	if h.cache() {
		return errCache
	}
	return h.ended(code)
}

// awake counts every byte of an answer as a sign of life.
type awake struct {
	to io.Writer
	h  *heard
}

func (a awake) Write(b []byte) (int, error) {
	a.h.alive()
	a.h.answered = a.h.answered || len(b) > 0
	return a.to.Write(b)
}

// kept holds an answer up to its limit.
type kept struct {
	b     []byte
	limit int64
}

func (k *kept) Write(b []byte) (int, error) {
	if int64(len(b)) > k.limit-int64(len(k.b)) {
		return 0, engine.ErrTooLarge
	}
	k.b = append(k.b, b...)
	return len(b), nil
}

func there(folder string) error {
	in, err := os.Stat(folder)
	switch {
	case errors.Is(err, fs.ErrNotExist), err == nil && !in.IsDir():
		return fs.ErrNotExist
	default:
		return nil
	}
}

func made(folder string) error {
	err := os.MkdirAll(folder, 0o700)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		return engine.ErrNoSpace
	default:
		return engine.ErrRefused
	}
}

// open answers for a folder that is not there before a container fails to mount it.
func open(areas ...engine.Area) error {
	if slices.ContainsFunc(areas, func(a engine.Area) bool { return a.Reach.Folder != "" && there(a.Reach.Folder) != nil }) {
		return engine.ErrNoArea
	}
	return nil
}
