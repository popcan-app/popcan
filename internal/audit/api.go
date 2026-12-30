package audit

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/speech"
	"github.com/popcan-app/popcan/internal/stats"
	"github.com/popcan-app/popcan/internal/usage"
)

type AuditPage struct {
	Entries  []AuditEntry `json:"entries"`
	Total    int64        `json:"total"`
	KeepDays int          `json:"keepDays"`
}

func owner(ctx context.Context) error {
	if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
		return huma.Error403Forbidden("owner only")
	}
	return nil
}

func Actor(e api.Event) string {
	if e.Principal.Kind == "token" {
		return "token:" + e.Principal.TokenID
	}
	if e.Principal.Kind == auth.KindMember {
		return "member:" + e.Principal.Person
	}
	return e.Principal.Kind
}

func Watch(s *api.Server, l *Log) {
	s.Observe(func(ctx context.Context, e api.Event) {
		if e.Operation == stats.Opened || e.Operation == speech.PlaceUsed || e.Operation == usage.HintSeen {
			return
		}
		_ = l.Record(ctx, Actor(e), e.Operation, e.Target, e.Status)
	})
}

func Register(s *api.Server, l *Log) {
	Watch(s, l)
	tags := []string{"Audit"}
	api.Register(s, huma.Operation{OperationID: "audit-list", Method: http.MethodGet, Path: "/api/v1/audit", Summary: "Changes made by the owner, tokens, agents and tasks, newest first", Tags: tags},
		func(ctx context.Context, in *struct {
			Before int64 `query:"before" minimum:"0"`
			Limit  int   `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body AuditPage }, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			es, err := l.List(ctx, in.Before, in.Limit)
			if errors.Is(err, ErrBadCursor) {
				return nil, huma.Error422UnprocessableEntity("bad cursor")
			}
			if err != nil {
				return nil, api.Err(err)
			}
			n, err := l.Count(ctx)
			if err != nil {
				return nil, api.Err(err)
			}
			return &struct{ Body AuditPage }{Body: AuditPage{Entries: es, Total: n, KeepDays: int(KeepFor.Hours() / 24)}}, nil
		})
	api.Register(s, huma.Operation{OperationID: "audit-export", Method: http.MethodGet, Path: "/api/v1/audit/export", Summary: "The whole audit log as JSON lines, with a signed trailer", Tags: tags},
		func(ctx context.Context, _ *struct{}) (*huma.StreamResponse, error) {
			if err := owner(ctx); err != nil {
				return nil, err
			}
			return &huma.StreamResponse{Body: func(hc huma.Context) {
				hc.SetHeader("Content-Type", "application/x-ndjson")
				hc.SetHeader("Content-Disposition", `attachment; filename="popcan-audit-`+l.now().UTC().Format("20060102-1504")+`.jsonl"`)
				hc.SetHeader("Cache-Control", "no-store")
				_ = l.Export(context.WithoutCancel(ctx), hc.BodyWriter())
			}}, nil
		})
}
