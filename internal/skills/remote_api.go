package skills

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

func RemoteErrToHTTP(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrRemoteNotConfigured):
		return huma.Error409Conflict("no remote is configured")
	case errors.Is(err, ErrNothingToPush):
		return huma.Error409Conflict("the skills repository has no commits yet")
	case errors.Is(err, ErrRemoteRejected):
		return huma.Error409Conflict("rejected: the remote branch has commits this server does not have; Popcan never force-pushes")
	case errors.Is(err, ErrHostKeyChanged):
		return huma.Error409Conflict("hostKeyChanged: the remote's host key differs from the trusted one; reset it only if you expected the change")
	case errors.Is(err, ErrRemoteChanged):
		return huma.Error409Conflict("changed: the mirror was changed during the push; push again")
	case errors.Is(err, ErrPushRunning):
		return huma.Error409Conflict("running: another push is still running")
	case errors.Is(err, ErrRemoteAuth):
		return huma.Error502BadGateway("refused: the remote refused the deploy key; add the public key with write access")
	case errors.Is(err, ErrRemoteNotFound):
		return huma.Error502BadGateway("notFound: the remote repository was not found")
	case errors.Is(err, ErrRemoteUnreachable):
		return huma.Error502BadGateway("unreachable: the remote could not be reached")
	case errors.Is(err, ErrRemoteFailed):
		return huma.Error502BadGateway("failed: the push failed")
	case errors.Is(err, ErrRemoteTimeout):
		return huma.Error504GatewayTimeout("timeout: the push timed out")
	case errors.Is(err, ErrSecretsUnavailable):
		return huma.Error503ServiceUnavailable("the Stash is unavailable")
	}
	return ErrToHTTP(err)
}

type remoteOut struct{ Body RemoteState }

func RegisterRemote(s *api.Server, rm *Remote) {
	tags := []string{"Skills"}
	op := func(id, method, path, summary, scope string) huma.Operation {
		return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: tags}, scope)
	}
	owned := func(ctx context.Context, f func() (RemoteState, error)) (*remoteOut, error) {
		if err := OwnerOnly(ctx); err != nil {
			return nil, err
		}
		st, err := f()
		if err != nil {
			return nil, RemoteErrToHTTP(err)
		}
		return &remoteOut{Body: st}, nil
	}
	api.Register(s, op("skills-status", http.MethodGet, "/api/v1/skills-status", "Branch of the git mirror and how many commits are not pushed yet", "skills.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body RemoteStatus }, error) {
			st, err := rm.Status(ctx)
			if err != nil {
				return nil, RemoteErrToHTTP(err)
			}
			return &struct{ Body RemoteStatus }{Body: st}, nil
		})
	api.Register(s, op("skills-remote", http.MethodGet, "/api/v1/skills-remote", "The git mirror of the skills repository (owner only)", "skills.read"),
		func(ctx context.Context, _ *struct{}) (*remoteOut, error) {
			return owned(ctx, func() (RemoteState, error) { return rm.Get(ctx) })
		})
	api.Register(s, op("skills-remote-put", http.MethodPut, "/api/v1/skills-remote", "Set the git mirror; the first call creates the deploy key (owner only)", "skills.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				URL    string `json:"url" minLength:"1" maxLength:"256" doc:"git@host:path/repo.git or ssh://git@host[:port]/path/repo.git"`
				Branch string `json:"branch,omitempty" maxLength:"100" doc:"Remote branch; empty means main"`
			}
		},
		) (*remoteOut, error) {
			return owned(ctx, func() (RemoteState, error) { return rm.Configure(ctx, in.Body.URL, in.Body.Branch) })
		})
	api.Register(s, op("skills-remote-delete", http.MethodDelete, "/api/v1/skills-remote", "Forget the git mirror and its deploy key (owner only)", "skills.write"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if err := OwnerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, RemoteErrToHTTP(rm.Delete(ctx))
		})
	api.Register(s, op("skills-remote-rotate-key", http.MethodPost, "/api/v1/skills-remote/rotate-key", "Replace the deploy key with a new pair (owner only)", "skills.write"),
		func(ctx context.Context, _ *struct{}) (*remoteOut, error) {
			return owned(ctx, func() (RemoteState, error) { return rm.RotateKey(ctx) })
		})
	api.Register(s, op("skills-remote-reset-host-key", http.MethodPost, "/api/v1/skills-remote/reset-host-key", "Forget the trusted host key; the next push trusts the key it sees (owner only)", "skills.write"),
		func(ctx context.Context, _ *struct{}) (*remoteOut, error) {
			return owned(ctx, func() (RemoteState, error) { return rm.ResetHostKey(ctx) })
		})
	api.Register(s, op("skills-push", http.MethodPost, "/api/v1/skills-remote/push", "Push the skills branch to the git mirror; never forces (owner only)", "skills.write"),
		func(ctx context.Context, _ *struct{}) (*remoteOut, error) {
			return owned(ctx, func() (RemoteState, error) { return rm.Push(ctx) })
		})
}
