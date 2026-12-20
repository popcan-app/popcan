package skills

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/npmget"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

// Packages gives a widget module the npm packages its package.json pins, vetted and bundled (internal/npmget).
type Packages interface {
	Get(ctx context.Context, pins npmget.Pins) (npmget.Bundle, error)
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

// packages gives the runner the module's bundle. When run is set the call must hold every package of the lock,
// which the owner approved as the needs npm:<name>@<version>; describe and tests run what they read anyway.
// Packages that are off stop a describe as a problem and a run as an outage, so no repair rewrites the module.
func (e engine) packages(ctx context.Context, files scripthost.Files, env scripthost.Env, run bool) (scripthost.Env, []string, error) {
	pins, err := PinsOf(files)
	if err != nil || len(pins) == 0 {
		return env, nil, err
	}
	var b npmget.Bundle
	if e.pkgs == nil {
		err = npmget.ErrOff
	} else {
		b, err = e.pkgs.Get(ctx, pins)
	}
	switch {
	case err == nil:
	case errors.Is(err, scripthost.ErrUnavailable):
		return env, nil, err
	case errors.Is(err, npmget.ErrOff) && run:
		return env, nil, fmt.Errorf("%w: %w", scripthost.ErrUnavailable, err)
	case errors.Is(err, npmget.ErrOff) || errors.Is(err, npmget.ErrRefused):
		return env, nil, fmt.Errorf("%w: %s", ErrInvalid, strings.TrimPrefix(strings.TrimPrefix(err.Error(), "npmget: "), "refused: "))
	default:
		return env, nil, fmt.Errorf("%w: packages: %w", ErrInvalid, err)
	}
	needs := b.Lock.Needs()
	if run {
		for _, n := range needs {
			if !scripthost.Granted(env.Granted, n) {
				return env, nil, fmt.Errorf("%w: the owner has not approved %s", scripthost.ErrCapability, strings.TrimPrefix(n, npmget.NeedPrefix))
			}
		}
	}
	env.Packages = &scripthost.Packages{Imports: b.Lock.Imports, Code: b.Code}
	return env, needs, nil
}

// withPackages gives every function of a module the needs of its lock, and only those: a package is approved
// with the code that imports it, and a new package or version waits for the owner like any new need.
func withPackages(fns []scripthost.FnSpec, needs []string) []scripthost.FnSpec {
	for i, f := range fns {
		own := slices.DeleteFunc(slices.Clone(f.Needs), func(n string) bool { return strings.HasPrefix(n, npmget.NeedPrefix) })
		own = append(own, needs...)
		slices.Sort(own)
		fns[i].Needs = slices.Compact(own)
	}
	return fns
}
