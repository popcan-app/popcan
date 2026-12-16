package skills

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/textcap"
)

// ErrWaiting ends a run that needs the owner: it lets go of the phone and goes on as a new run after the answer.
var ErrWaiting = fmt.Errorf("%w: waiting for the owner to sign in", scripthost.ErrScript)

const (
	maxSignInFields = 8
	maxSignInReason = 500
)

type SignInCaller struct {
	Skill string
	Run   string
	// After is the waiting run this one continues.
	After string
	// Draft runs are never continued: the author runs the draft again.
	Draft bool
	// Codes says whether the run may look for a code that arrived.
	Codes bool
}

type SignInAsk struct {
	App    string   `json:"app,omitempty"`
	Site   string   `json:"site,omitempty"`
	Fields []string `json:"fields"`
	Reason string   `json:"reason"`
	Again  bool     `json:"again,omitempty"`
}

// SignInGiven never holds a value, only what Fill needs to type it.
type SignInGiven struct {
	Reference string   `json:"reference"`
	Fields    []string `json:"fields"`
}

type SignInField struct {
	Text     string `json:"text"`
	Resource string `json:"id"`
	Desc     string `json:"desc"`
	Class    string `json:"class"`
	Index    *int   `json:"index"`
}

type SignInFill struct {
	Reference string
	Field     string
	Element   *SignInField
	Display   int
}

// SignIns is how the signin module reaches Stash and the owner. Request answers ErrWaiting when the owner has to answer first.
type SignIns interface {
	Request(ctx context.Context, c SignInCaller, r SignInAsk) (SignInGiven, error)
	Fill(ctx context.Context, c SignInCaller, f SignInFill) (moved bool, err error)
}

type signInScope struct {
	apps  []string
	hosts []string
	any   bool
}

func (s signInScope) allows(r SignInAsk) error {
	if s.any {
		return nil
	}
	if r.App != "" {
		pkg, _, ok := deviceapi.ParseAppTarget(r.App)
		if !ok {
			return errArgs
		}
		if !slices.Contains(s.apps, pkg) {
			return fmt.Errorf("%w: signing in to %s needs apps:%s", scripthost.ErrCapability, pkg, pkg)
		}
		return nil
	}
	host := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(r.Site, "https://"), "http://"))
	host, _, _ = strings.Cut(host, "/")
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if !slices.ContainsFunc(s.hosts, func(pat string) bool { return fetch.MatchHost(pat, host) }) {
		return fmt.Errorf("%w: signing in to %s needs it in meta.hosts", scripthost.ErrCapability, textcap.Line(host, 253))
	}
	return nil
}

func signInModule(svc SignIns, c SignInCaller, scope signInScope, defDisplay int) scripthost.Module {
	const need = "devices.control"
	return scripthost.Module{
		"request": {Need: need, Call: func(ctx context.Context, a []any) (any, error) {
			var in SignInAsk
			if len(a) == 0 || a[0] == nil {
				return nil, errArgs
			}
			if err := optObject(a, 0, &in); err != nil {
				return nil, errArgs
			}
			if (in.App == "") == (in.Site == "") || len(in.Fields) == 0 || len(in.Fields) > maxSignInFields || strings.TrimSpace(in.Reason) == "" || !textcap.Valid(in.Reason, maxSignInReason) {
				return nil, errArgs
			}
			if err := scope.allows(in); err != nil {
				return nil, err
			}
			if svc == nil {
				return nil, commErr(ErrCommUnavailable)
			}
			g, err := svc.Request(ctx, c, in)
			if err != nil {
				return nil, signInErr(err)
			}
			return g, nil
		}},
		"fill": {Need: need, Mutates: true, Call: func(ctx context.Context, a []any) (any, error) {
			ref, err := str(a, 0)
			if err != nil || len(ref) > 120 {
				return nil, errArgs
			}
			field, err := str(a, 1)
			if err != nil || len(field) > 60 {
				return nil, errArgs
			}
			f := SignInFill{Reference: ref, Field: field, Display: defDisplay}
			if len(a) > 2 && a[2] != nil {
				f.Element = &SignInField{}
				if err := optObject(a, 2, f.Element); err != nil {
					return nil, errArgs
				}
			}
			if len(a) > 3 && a[3] != nil {
				if f.Display, err = num(a, 3); err != nil {
					return nil, errArgs
				}
			}
			if svc == nil {
				return nil, commErr(ErrCommUnavailable)
			}
			moved, err := svc.Fill(ctx, c, f)
			if err != nil {
				return nil, signInErr(err)
			}
			return map[string]bool{"ok": true, "moved": moved}, nil
		}},
	}
}

func signInErr(err error) error {
	if errors.Is(err, ErrWaiting) || errors.Is(err, scripthost.ErrScript) {
		return err
	}
	return commErr(err)
}

type memSignIns struct{}

func (memSignIns) Request(_ context.Context, _ SignInCaller, r SignInAsk) (SignInGiven, error) {
	return SignInGiven{Reference: "stash:test", Fields: r.Fields}, nil
}

func (memSignIns) Fill(_ context.Context, _ SignInCaller, f SignInFill) (bool, error) {
	if f.Reference != "stash:test" {
		return false, errArgs
	}
	return false, nil
}

func testSignInModule() scripthost.Module {
	return signInModule(memSignIns{}, SignInCaller{Skill: "test"}, signInScope{any: true}, 0)
}
