package packs

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/packs/sources"
)

var (
	ErrNotFound = errors.New("packs: no such pack")
	ErrNotBuilt = errors.New("packs: this version of Popcan cannot do this yet")
	ErrOwner    = errors.New("packs: only the owner can do this")
	ErrNotice   = errors.New("packs: the owner has to agree to the notice first")
	ErrChanged  = errors.New("packs: the card changed since it was shown; look at it again")
	ErrConflict = errors.New("packs: files both sides changed need an answer")
	ErrFailing  = errors.New("packs: the own changes and the new version do not work together")
	ErrFits     = errors.New("packs: the pack does not fit here")
	ErrOwnSkill = errors.New("packs: there is a skill for this app already")
	ErrState    = errors.New("packs: this is not possible in the state the pack is in")
	ErrBusy     = errors.New("packs: the pack is being worked on")
	ErrInvalid  = errors.New("packs: this cannot be used")
	ErrSettings = errors.New("packs: a needed setting has no value")
	ErrNotReady = errors.New("packs: something of the share is still open")
	ErrAgree    = errors.New("packs: the owner has to accept the agreement of the source first")
	ErrNoFork   = errors.New("packs: the owner named no copy of the source yet")
	ErrStopped  = errors.New("packs: the source took this version back")
)

func errHTTP(err error) error {
	for _, x := range []struct {
		err          error
		status       int
		code, detail string
	}{
		{ErrNotBuilt, http.StatusNotImplemented, "not-built", "this version of Popcan cannot do this yet"},
		{ErrNotice, http.StatusConflict, "notice", "the owner has to read and accept the notice about packs in the panel first"},
		{ErrChanged, http.StatusConflict, "changed", "the card changed since it was shown; look at it again"},
		{ErrConflict, http.StatusConflict, "conflict", "files both sides changed need an answer"},
		{ErrFailing, http.StatusConflict, "failing", "the own changes and the new version do not work together"},
		{ErrFits, http.StatusConflict, "fits", "the pack does not fit here"},
		{ErrOwnSkill, http.StatusConflict, "own-skill", "there is a skill for this app already"},
		{ErrStopped, http.StatusConflict, "withdrawn", "the source took this version back"},
		{ErrState, http.StatusConflict, "state", "this is not possible in the state the pack is in"},
		{ErrNotReady, http.StatusConflict, "not-ready", "something of the share is still open"},
		{ErrAgree, http.StatusConflict, "agree", "the agreement of the source has to be accepted first"},
		{ErrNoFork, http.StatusConflict, "no-fork", "name your own copy of the source first"},
		{ErrBusy, http.StatusConflict, "busy", "the pack is being worked on"},
		{ErrSettings, http.StatusUnprocessableEntity, "settings", "a needed setting has no value"},
		{sources.ErrRefused, http.StatusConflict, "refused", "the pack has problems and is not offered"},
		{sources.ErrLimit, http.StatusConflict, "limit", "there are as many sources as fit"},
		{sources.ErrBehind, http.StatusConflict, "behind", "the copy of the repository is behind; bring it up to date there first"},
		{sources.ErrHostKey, http.StatusConflict, "host-key", "the host shows another key than before"},
		{sources.ErrDenied, http.StatusUnprocessableEntity, "denied", "the repository does not let this address or key in"},
		{sources.ErrKey, http.StatusConflict, "denied", "the key is not in the Stash"},
		{sources.ErrMissing, http.StatusUnprocessableEntity, "missing", "there is no repository at this address"},
		{sources.ErrNoPacks, http.StatusUnprocessableEntity, "no-packs", "there are no packs at this address"},
		{sources.ErrTooBig, http.StatusUnprocessableEntity, "too-big", "the repository is too big"},
		{sources.ErrUnavailable, http.StatusServiceUnavailable, "unavailable", "the host does not answer"},
	} {
		if errors.Is(err, x.err) {
			return api.Coded(x.status, x.code, x.detail)
		}
	}
	switch {
	case errors.Is(err, ErrOwner):
		return huma.Error403Forbidden("only the owner's own session can do this")
	case errors.Is(err, ErrNotFound), errors.Is(err, sources.ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid), errors.Is(err, sources.ErrInvalid):
		return huma.Error422UnprocessableEntity("this cannot be used")
	}
	return api.Err(err)
}

func owner(ctx context.Context) bool {
	p, _ := api.PrincipalFrom(ctx)
	return p.Kind == "owner"
}
