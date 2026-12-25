package serverlog

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

// Register serves the log to the owner's own session. A nil log is empty.
func Register(s *api.Server, l *Log) {
	tags := []string{"Admin"}
	api.Register(s, huma.Operation{OperationID: "system-log", Method: http.MethodGet, Path: "/api/v1/system/log", Summary: "What Popcan wrote down about its own work, newest first (owner session only)", Tags: tags},
		func(ctx context.Context, in *struct {
			Q        string `query:"q" maxLength:"100" doc:"Only lines with this text"`
			Problems bool   `query:"problems" doc:"Only warnings and errors"`
			Before   int64  `query:"before" minimum:"0" doc:"The next of the page before"`
			Limit    int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body LogPage }, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			if l == nil {
				return &struct{ Body LogPage }{Body: LogPage{Lines: []LogLine{}}}, nil
			}
			p, err := l.Page(ctx, Filter{Text: in.Q, Problems: in.Problems, Before: in.Before, Limit: in.Limit})
			return &struct{ Body LogPage }{Body: p}, api.Err(err)
		})
	api.Register(s, huma.Operation{OperationID: "system-log-file", Method: http.MethodGet, Path: "/api/v1/system/log/file", Summary: "The whole server log as a text file (owner session only)", Tags: tags},
		func(ctx context.Context, _ *struct{}) (*huma.StreamResponse, error) {
			if err := api.OwnerOnly(ctx); err != nil {
				return nil, err
			}
			var b []byte
			if l != nil {
				var err error
				if b, err = l.Text(ctx); err != nil {
					return nil, api.Err(err)
				}
			}
			return &huma.StreamResponse{Body: func(hc huma.Context) {
				hc.SetHeader("Content-Type", "text/plain; charset=utf-8")
				hc.SetHeader("Content-Disposition", `attachment; filename="popcan-server.log"`)
				hc.SetHeader("X-Content-Type-Options", "nosniff")
				hc.SetHeader("Cache-Control", "no-store")
				_, _ = hc.BodyWriter().Write(b)
			}}, nil
		})
}
