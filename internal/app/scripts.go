package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/audit"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner"
	"github.com/popcan-app/popcan/internal/scripthost/typecheck"
	"github.com/popcan-app/popcan/internal/serverlog"
	"github.com/popcan-app/popcan/internal/skills"
)

const (
	prepareFirst = 2 * time.Second
	prepareMax   = 5 * time.Minute
)

type Option func(*App)

// WithScripts runs skills with e.
func WithScripts(e scripthost.Engine) Option { return func(a *App) { a.scripts = e } }

// WithScriptContainer runs skills in a container of the image in agents.image, in the time zone zone (TZ).
// Only the server asks for it: without an engine nothing runs a skill and nothing starts a container.
func WithScriptContainer(zone string) Option {
	return func(a *App) { a.scriptContainer, a.scriptZone = true, zone }
}

// WithRestored says that the database is an earlier one that a restore just put in place.
// madeAt is when that backup was made, 0 when it does not say.
func WithRestored(madeAt int64) Option {
	return func(a *App) { a.restored, a.madeAt = true, madeAt }
}

// WithStop gives the panel's restart the way the server ends by itself.
func WithStop(stop context.CancelFunc) Option { return func(a *App) { a.stop = stop } }

// WithLog shows the server's own log in the panel.
func WithLog(l *serverlog.Log) Option { return func(a *App) { a.serverLog = l } }

// noScripts is the engine of the commands that never run a skill.
type noScripts struct{}

func (noScripts) Describe(context.Context, scripthost.Files, string, scripthost.Env) (scripthost.Description, error) {
	return scripthost.Description{}, scripthost.ErrUnavailable
}

func (noScripts) Call(context.Context, scripthost.Files, string, string, json.RawMessage, bool, scripthost.Env) (json.RawMessage, error) {
	return nil, scripthost.ErrUnavailable
}

func (noScripts) Test(context.Context, scripthost.Files, string, scripthost.Env) ([]scripthost.TestOutcome, error) {
	return nil, scripthost.ErrUnavailable
}

func (noScripts) Lint(context.Context, scripthost.Files) []scripthost.Problem { return nil }

func (noScripts) Checks(context.Context, scripthost.Files) ([]scripthost.Check, error) {
	return nil, scripthost.ErrUnavailable
}

func (noScripts) Analyze(context.Context, scripthost.Files, scripthost.LintSpec) ([]scripthost.Problem, error) {
	return nil, scripthost.ErrUnavailable
}

// scriptEngines are the one skills run in and the one of the functions visitors call. Each has a container of its own, so that
// visitors neither slow down nor touch what runs for the owner; the second one starts with the first call.
func (a *App) scriptEngines(ctx context.Context) (own, visitors scripthost.Engine, err error) {
	switch {
	case a.scripts != nil:
		return a.scripts, a.scripts, nil
	case !a.scriptContainer:
		return noScripts{}, noScripts{}, nil
	}
	owner, err := a.engineOwner(ctx)
	if err != nil {
		return nil, nil, err
	}
	link := docker.NewRunners(owner, func(ctx context.Context) docker.Config {
		return docker.Config{Socket: a.Settings.Get(ctx, "docker.socket"), Image: a.Settings.Get(ctx, "agents.image"), Log: a.Log, Find: a.find}
	})
	start := func() scripthost.Engine {
		pool := runner.NewPool(link, runner.Options{Zone: a.scriptZone})
		a.closers = append(a.closers, pool.Close)
		return runner.New(pool)
	}
	a.sweepScripts = link.Sweep
	return start(), start(), nil
}

// engineOwner names this server on a Docker engine it may share with others.
func (a *App) engineOwner(ctx context.Context) (string, error) {
	signer, err := audit.OpenSigner(ctx, a.Store.Q, time.Now)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(signer.PublicKey())
	return hex.EncodeToString(sum[:8]), nil
}

func (a *App) findTypeScript(sk *skills.Service) {
	if !a.scriptContainer {
		return
	}
	self, _ := os.Executable()
	wd, _ := os.Getwd()
	tsc := typecheck.Find(self, wd)
	sk.SetTypeScript(tsc)
	if tsc == "" {
		a.Log.Info("skills type check unavailable: no TypeScript compiler beside the binary")
	}
}

// prepareSkills reads the skills in the background, so an image that downloads or an engine that is
// down does not hold the server's start, and goes on until every skill is read.
func (a *App) prepareSkills(ctx context.Context, sk *skills.Service) {
	if a.scripts == nil && !a.scriptContainer {
		return
	}
	read := make(chan struct{})
	a.skillsRead, a.skillsAnew = read, make(chan struct{}, 1)
	a.background(ctx, func(ctx context.Context) {
		once := sync.OnceFunc(func() { close(read) })
		for {
			a.readSkills(ctx, sk, once)
			select {
			case <-ctx.Done():
				return
			case <-a.skillsAnew:
			}
		}
	})
}

func (a *App) readSkills(ctx context.Context, sk *skills.Service, once func()) {
	swept, told := a.sweepScripts == nil, false
	for wait := prepareFirst; ; wait = min(2*wait, prepareMax) {
		if !swept {
			swept = a.sweepScripts(ctx) == nil
		}
		err := sk.Prepare(ctx)
		if ctx.Err() != nil {
			return
		}
		away := errors.Is(err, scripthost.ErrUnavailable)
		if err != nil && !away {
			a.Log.Warn("skills could not be read; it is tried again at the next start", "err", err)
		}
		if !away {
			once()
			if swept {
				return
			}
		}
		if away && !told {
			told = true
			a.Log.Info("skills wait for their runtime; it is tried again until it works", "err", err)
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}
