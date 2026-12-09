package peersapi

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/contracts/id"
	"github.com/popcan-app/contracts/join"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/peers"
)

type Self struct {
	ID        string         `json:"id" doc:"This server's ID: its Ed25519 public key in bech32m, the key joined servers pin"`
	Short     string         `json:"short" doc:"The ID shortened for display"`
	PublicKey string         `json:"publicKey" doc:"The same Ed25519 public key in standard base64"`
	Relay     string         `json:"relay" enum:"off,starting,on" doc:"Whether servers can reach each other through the popcan.app relay"`
	Rotating  bool           `json:"rotating" doc:"A new signing key waits for the main server to pin it"`
	KeySince  time.Time      `json:"keySince" doc:"When this server's signing key was made or last rotated"`
	Servers   []peers.Server `json:"servers"`
}

type Rotated struct {
	State     string   `json:"state" enum:"done,waiting" doc:"done: the new key is in use; waiting: the main server pins it the next time it reaches this server"`
	ID        string   `json:"id" doc:"This server's id after the rotation (still the old one while waiting)"`
	Unreached []string `json:"unreached" doc:"Joined servers that did not pin the new key; they have to join again"`
}

type Unreachable struct{ Servers []string }

func (e *Unreachable) Error() string { return "peersapi: joined servers are not reachable" }

type Rotator interface {
	RotateKey(ctx context.Context, force bool) (Rotated, error)
}

func notFound(err error, what string) error {
	if errors.Is(err, peers.ErrNotFound) {
		return huma.Error404NotFound(what)
	}
	return api.Err(err)
}

type Auth struct {
	Rotator Rotator
	SignIns api.SignIns
	Window  func(context.Context) time.Duration
	Now     func() time.Time
}

func (a Auth) recent(ctx context.Context) error {
	if a.SignIns == nil || a.Window == nil {
		return huma.Error403Forbidden("only the owner's own session can do this")
	}
	now := time.Now
	if a.Now != nil {
		now = a.Now
	}
	return api.RecentOwner(ctx, a.SignIns, a.Window(ctx), now())
}

func roleErr(err error) error {
	if errors.Is(err, peers.ErrRole) {
		return huma.Error409Conflict("a server has at most one main server, and a main server joins no other")
	}
	return err
}

func Register(s *api.Server, p *peers.Service, auth Auth) {
	tags := []string{"Servers"}
	api.Register(s, api.Scoped(huma.Operation{OperationID: "servers-list", Method: http.MethodGet, Path: "/api/v1/servers", Summary: "This server's id and the servers joined with it", Tags: tags}, "servers.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body Self }, error) {
			list, err := p.Servers(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			_, rotating := p.PendingRotation()
			self := p.ID()
			return &struct{ Body Self }{Body: Self{
				ID:        self,
				Short:     id.Short(self),
				PublicKey: base64.StdEncoding.EncodeToString(p.PublicKey()),
				Relay:     p.RelayState(ctx),
				Rotating:  rotating,
				KeySince:  p.KeySince(ctx),
				Servers:   list,
			}}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{
		OperationID: "servers-rotate-key", Method: http.MethodPost, Path: "/api/v1/servers/rotate-key",
		Summary:     "Rotate this server's signing key",
		Description: "The key servers pair with and the audit export is signed with. A main server sends the new key, signed by both keys, to every joined server before it switches; a joined server waits until its main server pins the new key. 409 lists joined servers that cannot be reached now; `force` rotates anyway and they have to join again.",
		Tags:        tags,
	}, "servers.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				Force bool `json:"force,omitempty"`
			}
		},
		) (*struct{ Body Rotated }, error) {
			if err := auth.recent(ctx); err != nil {
				return nil, err
			}
			if auth.Rotator == nil {
				return nil, huma.Error501NotImplemented("key rotation is not available")
			}
			r, err := auth.Rotator.RotateKey(ctx, in.Body.Force)
			if u, ok := errors.AsType[*Unreachable](err); ok {
				return nil, huma.Error409Conflict("joined servers are not reachable", &huma.ErrorDetail{Location: "body.force", Message: strings.Join(u.Servers, ","), Value: len(u.Servers)})
			}
			if err != nil {
				return nil, api.Err(err)
			}
			return &struct{ Body Rotated }{Body: r}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "servers-remove", Method: http.MethodDelete, Path: "/api/v1/servers/{id}", Summary: "Forget a joined server", Tags: tags}, "servers.write"),
		func(ctx context.Context, in *struct {
			ID string `path:"id" maxLength:"100"`
		},
		) (*struct{}, error) {
			return &struct{}{}, notFound(p.Remove(ctx, in.ID), "no such server")
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "join-token-create", Method: http.MethodPost, Path: "/api/v1/servers/tokens", Summary: "Show a sync token another server can join with", Tags: tags}, "servers.write"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body peers.Token }, error) {
			if err := auth.recent(ctx); err != nil {
				return nil, err
			}
			t, err := p.NewToken(ctx)
			if errors.Is(err, join.ErrFull) {
				return nil, huma.Error409Conflict("too many live sync tokens")
			}
			if errors.Is(err, peers.ErrRole) {
				return nil, roleErr(err)
			}
			if err != nil {
				return nil, api.Err(err)
			}
			return &struct{ Body peers.Token }{Body: t}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "join-token-revoke", Method: http.MethodDelete, Path: "/api/v1/servers/tokens/{id}", Summary: "Revoke a sync token", Tags: tags}, "servers.write"),
		func(_ context.Context, in *struct {
			ID string `path:"id" maxLength:"16"`
		},
		) (*struct{}, error) {
			return &struct{}{}, notFound(p.RevokeToken(in.ID), "no such token")
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "join-pending", Method: http.MethodGet, Path: "/api/v1/servers/pending", Summary: "Servers waiting for the owner to compare emoji and approve", Tags: tags}, "servers.read"),
		func(context.Context, *struct{}) (*struct{ Body []peers.Pending }, error) {
			return &struct{ Body []peers.Pending }{Body: p.Pending()}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "join-decide", Method: http.MethodPost, Path: "/api/v1/servers/pending/{id}", Summary: "Approve or decline a joining server", Tags: tags}, "servers.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"16"`
			Body struct {
				Accept      bool   `json:"accept"`
				Fingerprint string `json:"fingerprint,omitempty" maxLength:"16" doc:"The fingerprint shown beside the emoji the owner compared; needed to accept"`
			}
		},
		) (*struct{}, error) {
			if err := auth.recent(ctx); err != nil {
				return nil, err
			}
			err := p.Decide(ctx, in.ID, in.Body.Accept, in.Body.Fingerprint)
			switch {
			case errors.Is(err, peers.ErrExpired):
				return nil, huma.Error409Conflict("the sync token expired; show a new one")
			case errors.Is(err, peers.ErrGone):
				return nil, huma.Error409Conflict("the other server stopped waiting")
			case errors.Is(err, peers.ErrRole):
				return nil, roleErr(err)
			}
			if errors.Is(err, peers.ErrCodes) {
				return nil, huma.Error409Conflict("the codes are not the ones of this join")
			}
			if errors.Is(err, peers.ErrState) {
				return nil, huma.Error409Conflict("already decided")
			}
			return &struct{}{}, notFound(err, "no such pending server")
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "join-start", Method: http.MethodPost, Path: "/api/v1/servers/join", Summary: "Join another server with its sync token", Tags: tags}, "servers.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				Token   string `json:"token" maxLength:"512"`
				Address string `json:"address,omitempty" maxLength:"262"`
			}
		},
		) (*struct{ Body peers.Attempt }, error) {
			if err := auth.recent(ctx); err != nil {
				return nil, err
			}
			a, err := p.Join(ctx, in.Body.Token, in.Body.Address)
			switch {
			case errors.Is(err, join.ErrToken), errors.Is(err, peers.ErrNoRoute), errors.Is(err, peers.ErrRelayOff):
				return nil, huma.Error422UnprocessableEntity(err.Error())
			case errors.Is(err, peers.ErrState):
				return nil, huma.Error429TooManyRequests("too many join attempts")
			case errors.Is(err, peers.ErrRole):
				return nil, roleErr(err)
			case err != nil:
				return nil, api.Err(err)
			}
			return &struct{ Body peers.Attempt }{Body: a}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "join-attempt", Method: http.MethodGet, Path: "/api/v1/servers/join/{id}", Summary: "State of a join this server started", Tags: tags}, "servers.read"),
		func(_ context.Context, in *struct {
			ID string `path:"id" maxLength:"16"`
		},
		) (*struct{ Body peers.Attempt }, error) {
			a, err := p.Attempt(in.ID)
			if err != nil {
				return nil, notFound(err, "no such join")
			}
			return &struct{ Body peers.Attempt }{Body: a}, nil
		})
}
