package skills

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/popcan-app/popcan/internal/npmget"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

// Packages gives a widget module the packages its package.json pins, vetted and bundled (internal/npmget).
type Packages interface {
	Get(ctx context.Context, pins npmget.Pins) (npmget.Bundle, error)
	// Cached never reaches the registry or the bundler: a bundle that is not kept is npmget.ErrNotReady.
	Cached(ctx context.Context, pins npmget.Pins) (npmget.Bundle, error)
}

// PinsOf reads the packages a widget module pins in its package.json; other skills have none.
func PinsOf(files scripthost.Files) (npmget.Pins, error) {
	src, ok := files[workspace.Manifest]
	if !ok || !isModule(files) {
		return nil, nil
	}
	pins, err := npmget.ParsePins([]byte(src))
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrInvalid, strings.TrimPrefix(err.Error(), "npmget: "))
	}
	return pins, nil
}

type packageUse int

const (
	// forCheck reads a module to save or test it: bad pins and refused packages are its problems.
	forCheck packageUse = iota
	// forRun runs a saved module: pins it was saved without are left alone, as before packages.
	forRun
)

type cachedOnlyKey struct{}

// cachedOnly marks drawing: a view takes a module's bundle from the cache only, so opening a widget never reaches
// the registry or starts a bundle session.
func cachedOnly(ctx context.Context) context.Context {
	return context.WithValue(ctx, cachedOnlyKey{}, true)
}

// packages gives the runner the module's bundle. Packages are always on and need no approval (DECISIONS 219).
func (e engine) packages(ctx context.Context, files scripthost.Files, env scripthost.Env, use packageUse) (scripthost.Env, error) {
	pins, err := PinsOf(files)
	if err != nil && use == forRun {
		return env, nil
	}
	if err != nil || len(pins) == 0 {
		return env, err
	}
	if e.pkgs == nil {
		return env, fmt.Errorf("%w: nothing here bundles packages", scripthost.ErrUnavailable)
	}
	get := e.pkgs.Get
	if ctx.Value(cachedOnlyKey{}) != nil {
		get = e.pkgs.Cached
	}
	b, err := get(ctx, pins)
	switch {
	case err == nil:
	case errors.Is(err, scripthost.ErrUnavailable):
		return env, err
	case errors.Is(err, npmget.ErrRefused):
		return env, fmt.Errorf("%w: %s", ErrInvalid, strings.TrimPrefix(strings.TrimPrefix(err.Error(), "npmget: "), "refused: "))
	default:
		return env, fmt.Errorf("%w: packages: %w", ErrInvalid, err)
	}
	env.Packages = &scripthost.Packages{Imports: b.Lock.Imports, Code: b.Code}
	return env, nil
}
