package trace

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

type workPath struct {
	Work string `path:"work" maxLength:"80"`
}

func ownerOnly(ctx context.Context) error {
	if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
		return huma.Error403Forbidden("only the owner reads traces")
	}
	return nil
}

func errHTTP(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, ErrInvalid):
		return huma.Error400BadRequest(err.Error())
	}
	return huma.Error500InternalServerError("trace storage failed")
}

func Register(s *api.Server, st *Store) {
	tags := []string{"Traces"}
	op := func(id, method, path, summary, scope string) huma.Operation {
		return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: tags}, scope)
	}
	api.Register(s, op("traces-list", http.MethodGet, "/api/v1/traces", "Traces of works, newest first (owner only)", "skills.read"),
		func(ctx context.Context, in *struct {
			Limit int `query:"limit" minimum:"0" maximum:"500"`
		},
		) (*struct{ Body []TraceSummary }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			l, err := st.List(ctx, in.Limit)
			return &struct{ Body []TraceSummary }{Body: l}, errHTTP(err)
		})
	api.Register(s, op("traces-get", http.MethodGet, "/api/v1/traces/{work}", "Records of one trace (owner only)", "skills.read"),
		func(ctx context.Context, in *struct {
			Work  string `path:"work" maxLength:"80"`
			After int64  `query:"after" minimum:"0"`
			Limit int    `query:"limit" minimum:"0" maximum:"500"`
		},
		) (*struct{ Body []TraceRecord }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			l, err := st.Records(ctx, in.Work, in.After, in.Limit)
			return &struct{ Body []TraceRecord }{Body: l}, errHTTP(err)
		})
	blob := op("traces-blob", http.MethodGet, "/api/v1/traces/{work}/records/{record}/blob", "The blob of a trace record (owner only)", "skills.read")
	blob.Responses = map[string]*huma.Response{"200": {Description: "Raw bytes", Content: map[string]*huma.MediaType{"application/octet-stream": {}}}}
	api.Register(s, blob, func(ctx context.Context, in *struct {
		Work   string `path:"work" maxLength:"80"`
		Record int64  `path:"record" minimum:"1"`
	},
	) (*struct {
		ContentType string `header:"Content-Type"`
		Disposition string `header:"Content-Disposition"`
		NoSniff     string `header:"X-Content-Type-Options"`
		Body        []byte
	}, error,
	) {
		if err := ownerOnly(ctx); err != nil {
			return nil, err
		}
		b, err := st.Blob(ctx, in.Work, in.Record)
		if err != nil {
			return nil, errHTTP(err)
		}
		return &struct {
			ContentType string `header:"Content-Type"`
			Disposition string `header:"Content-Disposition"`
			NoSniff     string `header:"X-Content-Type-Options"`
			Body        []byte
		}{"application/octet-stream", "attachment", "nosniff", b}, nil
	})
	api.Register(s, op("traces-delete", http.MethodDelete, "/api/v1/traces/{work}", "Delete a trace with its blobs (owner only)", "skills.write"),
		func(ctx context.Context, in *workPath) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, errHTTP(st.Delete(ctx, in.Work))
		})
}
