package skills

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/textcap"
)

// ErrWaiting ends a run that needs the owner: it lets go of the phone and goes on as a new run after the answer.
var ErrWaiting = fmt.Errorf("%w: waiting for the owner", scripthost.ErrScript)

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
	// Slot is the approved Stash slot the values come from, with its profile when there is one for each.
	Slot    *declare.DeclaredSlot `json:"-"`
	Profile int                   `json:"-"`
}

// SignInGiven never holds a value, only what Fill needs to type it.
type SignInGiven struct {
	Reference string   `json:"reference"`
	Fields    []string `json:"fields"`
	// ByOwner says that the owner signed in on the phone themselves, so nothing is left to type.
	ByOwner bool `json:"byOwner"`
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

// SignInFilled says how typing went. ByOwner says that nothing was typed, because the owner signed in on the phone.
type SignInFilled struct {
	Moved   bool
	ByOwner bool
}

// SignIns is how the signin module reaches Stash and the owner. Request answers ErrWaiting when the owner has to answer first.
type SignIns interface {
	Request(ctx context.Context, c SignInCaller, r SignInAsk) (SignInGiven, error)
	Fill(ctx context.Context, c SignInCaller, f SignInFill) (SignInFilled, error)
}

type signInScope struct {
	apps    []string
	hosts   []string
	any     bool
	profile int
	slot    func(ctx context.Context, key string) (declare.DeclaredSlot, error)
	// card asks the owner before a card is used, and refuses in a function that does not pay.
	card func(ctx context.Context, s declare.DeclaredSlot, place string) error
}

// fill completes a request that names a slot. What the script claims about the slot is not read: only its key is.
func (s signInScope) fill(ctx context.Context, in *SignInAsk, raw json.RawMessage) error {
	var key string
	if json.Unmarshal(raw, &key) != nil {
		var d struct {
			Key string `json:"key"`
		}
		if json.Unmarshal(raw, &d) != nil {
			return errArgs
		}
		key = d.Key
	}
	if s.slot == nil {
		return commErr(ErrCommUnavailable)
	}
	sl, err := s.slot(ctx, key)
	if err != nil {
		return err
	}
	if in.App == "" && in.Site == "" {
		switch {
		case len(sl.Apps) == 1 && len(sl.Sites) == 0:
			in.App = deviceapi.FormatAppTarget(sl.Apps[0], s.profile)
		case len(sl.Sites) == 1 && len(sl.Apps) == 0:
			in.Site = sl.Sites[0]
		default:
			return askErr("the slot %s is for several places; name the app or the site too", sl.Key)
		}
	}
	in.Profile = s.profile
	if in.App != "" {
		pkg, user, ok := deviceapi.ParseAppTarget(in.App)
		if !ok {
			return errArgs
		}
		if !slices.Contains(sl.Apps, pkg) {
			return askErr("the slot %s is not for %s", sl.Key, pkg)
		}
		in.Profile = user
	} else if !slices.Contains(sl.Sites, siteHost(in.Site)) {
		return askErr("the slot %s is not for %s", sl.Key, textcap.Line(in.Site, 253))
	}
	if !sl.PerProfile {
		in.Profile = 0
	}
	if len(in.Fields) == 0 {
		in.Fields = slices.Clone(sl.Fields)
	}
	for _, f := range in.Fields {
		if !slices.Contains(sl.Fields, f) && (f != "code" || sl.Kind != declare.KindAccount) {
			return askErr("the slot %s has no field %s", sl.Key, strconv.Quote(textcap.Line(f, 60)))
		}
	}
	if in.Reason == "" {
		in.Reason = sl.Reason
	}
	if in.Reason == "" {
		in.Reason = "The skill needs " + sl.Title
	}
	in.Slot = &sl
	return nil
}

func siteHost(site string) string {
	host := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(site, "https://"), "http://"))
	host, _, _ = strings.Cut(host, "/")
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return host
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
	host := siteHost(r.Site)
	if !slices.ContainsFunc(s.hosts, func(pat string) bool { return fetch.MatchHost(pat, host) }) {
		return fmt.Errorf("%w: signing in to %s needs it in meta.hosts", scripthost.ErrCapability, textcap.Line(host, 253))
	}
	return nil
}

func signInModule(svc SignIns, c SignInCaller, scope signInScope, defDisplay int) scripthost.Module {
	const need = "devices.control"
	return scripthost.Module{
		"request": {Need: need, Call: func(ctx context.Context, a []any) (any, error) {
			var wire struct {
				SignInAsk
				Slot json.RawMessage `json:"slot"`
			}
			if len(a) == 0 || a[0] == nil {
				return nil, errArgs
			}
			if err := optObject(a, 0, &wire); err != nil {
				return nil, errArgs
			}
			in := wire.SignInAsk
			if len(wire.Slot) > 0 && string(wire.Slot) != "null" {
				if err := scope.fill(ctx, &in, wire.Slot); err != nil {
					return nil, err
				}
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
			if in.Slot != nil && in.Slot.Kind == declare.KindCard {
				if scope.card == nil {
					return nil, commErr(ErrCommUnavailable)
				}
				if err := scope.card(ctx, *in.Slot, cmp.Or(in.App, in.Site)); err != nil {
					return nil, err
				}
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
			done, err := svc.Fill(ctx, c, f)
			if err != nil {
				return nil, signInErr(err)
			}
			return map[string]bool{"ok": true, "moved": done.Moved, "byOwner": done.ByOwner}, nil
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

func (memSignIns) Fill(_ context.Context, _ SignInCaller, f SignInFill) (SignInFilled, error) {
	if f.Reference != "stash:test" {
		return SignInFilled{}, errArgs
	}
	return SignInFilled{}, nil
}

// testSignInModule knows no approval, so a test names the places of a slot itself when it has several.
func testSignInModule() scripthost.Module {
	m := signInModule(memSignIns{}, SignInCaller{Skill: "test"}, signInScope{any: true}, 0)
	request := m["request"]
	inner := request.Call
	request.Call = func(ctx context.Context, a []any) (any, error) {
		if len(a) > 0 {
			if in, ok := a[0].(map[string]any); ok && in["slot"] != nil {
				sl, _ := in["slot"].(map[string]any)
				with := map[string]any{"app": "com.example.test", "fields": sl["fields"], "reason": "test"}
				if with["fields"] == nil {
					with["fields"] = []any{"login", "password"}
				}
				return inner(ctx, []any{with})
			}
		}
		return inner(ctx, a)
	}
	m["request"] = request
	return m
}
