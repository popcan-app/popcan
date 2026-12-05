package agentdata

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
)

func errHTTP(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid request")
	case errors.Is(err, ErrDenied):
		return huma.Error403Forbidden("only reading statements are allowed here")
	case errors.Is(err, ErrTooLarge):
		return huma.Error422UnprocessableEntity("a limit was hit")
	case errors.Is(err, ErrFailed):
		return huma.Error422UnprocessableEntity("the statement failed")
	}
	return huma.Error500InternalServerError("storage failure")
}

func ownerOnly(ctx context.Context) error {
	if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" {
		return huma.Error403Forbidden("only the owner can do this")
	}
	return nil
}

type ownerPath struct {
	Kind string `path:"kind" enum:"skill,task,agent"`
	ID   string `path:"id" maxLength:"64"`
}

func owner(kind, id string) (Owner, error) {
	o := Owner{Kind: kind, ID: id}
	if !o.Valid() {
		return Owner{}, ErrInvalid
	}
	return o, nil
}

func validFile(f string) error {
	if !ValidFile(f) {
		return ErrInvalid
	}
	return nil
}

type QueryBody struct {
	SQL    string `json:"sql" minLength:"1" maxLength:"100000"`
	Params []any  `json:"params,omitempty" maxItems:"100"`
}

func Register(s *api.Server, st *Store) {
	tags := []string{"Agent data"}
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agentdata-owners", Method: http.MethodGet, Path: "/api/v1/agentdata", Summary: "Owners of agent data with their files and sizes", Tags: tags}, "data.read"),
		func(_ context.Context, _ *struct{}) (*struct{ Body []OwnerInfo }, error) {
			l, err := st.Owners()
			return &struct{ Body []OwnerInfo }{Body: l}, errHTTP(err)
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agentdata-tables", Method: http.MethodGet, Path: "/api/v1/agentdata/{kind}/{id}/files/{file}/tables", Summary: "Tables of one data file with columns, indexes and row counts", Tags: tags}, "data.read"),
		func(ctx context.Context, in *struct {
			Kind string `path:"kind" enum:"skill,task,agent"`
			ID   string `path:"id" maxLength:"64"`
			File string `path:"file" maxLength:"40"`
		},
		) (*struct{ Body []Table }, error) {
			o, err := owner(in.Kind, in.ID)
			if err == nil {
				err = validFile(in.File)
			}
			if err != nil {
				return nil, errHTTP(err)
			}
			t, err := st.Tables(ctx, o, in.File)
			return &struct{ Body []Table }{Body: t}, errHTTP(err)
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agentdata-rows", Method: http.MethodGet, Path: "/api/v1/agentdata/{kind}/{id}/files/{file}/tables/{table}/rows", Summary: "A page of rows of one table", Tags: tags}, "data.read"),
		func(ctx context.Context, in *struct {
			Kind   string `path:"kind" enum:"skill,task,agent"`
			ID     string `path:"id" maxLength:"64"`
			File   string `path:"file" maxLength:"40"`
			Table  string `path:"table" maxLength:"128"`
			Limit  int    `query:"limit" minimum:"0" maximum:"1000"`
			Offset int    `query:"offset" minimum:"0" maximum:"100000000"`
		},
		) (*struct{ Body Result }, error) {
			o, err := owner(in.Kind, in.ID)
			if err == nil {
				err = validFile(in.File)
			}
			if err != nil {
				return nil, errHTTP(err)
			}
			if in.Limit == 0 {
				in.Limit = 100
			}
			r, err := st.Rows(ctx, o, in.File, in.Table, in.Limit, in.Offset)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &struct{ Body Result }{Body: r}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agentdata-query", Method: http.MethodPost, Path: "/api/v1/agentdata/{kind}/{id}/files/{file}/query", Summary: "Run a read-only SQL statement", Tags: tags}, "data.read"),
		func(ctx context.Context, in *struct {
			Kind string `path:"kind" enum:"skill,task,agent"`
			ID   string `path:"id" maxLength:"64"`
			File string `path:"file" maxLength:"40"`
			Body QueryBody
		},
		) (*struct{ Body Result }, error) {
			o, err := owner(in.Kind, in.ID)
			if err == nil {
				err = validFile(in.File)
			}
			if err != nil {
				return nil, errHTTP(err)
			}
			r, err := st.Query(ctx, o, in.File, in.Body.SQL, in.Body.Params, ModeRead)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &struct{ Body Result }{Body: r}, nil
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agentdata-policy", Method: http.MethodGet, Path: "/api/v1/agentdata/{kind}/{id}/policy", Summary: "Who may write and change the schema of an owner's data", Tags: tags}, "data.read"),
		func(ctx context.Context, in *ownerPath) (*struct{ Body Policy }, error) {
			o, err := owner(in.Kind, in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			p, err := st.Policy(ctx, o)
			return &struct{ Body Policy }{Body: p}, errHTTP(err)
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agentdata-policy-set", Method: http.MethodPut, Path: "/api/v1/agentdata/{kind}/{id}/policy", Summary: "Change the data policy of an owner", Tags: tags}, "data.write"),
		func(ctx context.Context, in *struct {
			Kind string `path:"kind" enum:"skill,task,agent"`
			ID   string `path:"id" maxLength:"64"`
			Body Policy
		},
		) (*struct{ Body Policy }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			o, err := owner(in.Kind, in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			p, err := st.SetPolicy(ctx, o, in.Body)
			return &struct{ Body Policy }{Body: p}, errHTTP(err)
		})
	api.Register(s, api.Scoped(huma.Operation{OperationID: "agentdata-reset", Method: http.MethodDelete, Path: "/api/v1/agentdata/{kind}/{id}", Summary: "Delete every data file of an owner", Tags: tags}, "data.write"),
		func(ctx context.Context, in *ownerPath) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			o, err := owner(in.Kind, in.ID)
			if err != nil {
				return nil, errHTTP(err)
			}
			return &struct{}{}, errHTTP(st.Reset(o))
		})
}
