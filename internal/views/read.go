package views

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

// RenderedView says how fresh what a view of a skill drew is.
type RenderedView struct {
	Skill      string       `json:"skill"`
	Name       string       `json:"name"`
	Kind       string       `json:"kind" enum:"widget,wallet,page"`
	Sizes      []string     `json:"sizes,omitempty" enum:"s,m,l,w"`
	Widget     string       `json:"widget,omitempty" doc:"The widget the view draws"`
	Items      int          `json:"items,omitempty" doc:"How many Wallet items the view drew"`
	RenderedAt int64        `json:"renderedAt,omitempty" doc:"Absent when it was never drawn"`
	Error      string       `json:"error,omitempty" doc:"Why the last try failed; what was drawn before stays"`
	ErrorAt    int64        `json:"errorAt,omitempty"`
	Clock      int          `json:"clock,omitempty" doc:"It shows the time, drawn again every so many minutes while it is in use"`
	Weather    bool         `json:"weather,omitempty" doc:"It shows the weather"`
	Advice     []ViewAdvice `json:"advice,omitempty" doc:"Taps of what it drew whose function needs words, a picture or a choice first, which a tap cannot give"`
}

// List is the state of every view, of one skill when slug is given.
func (s *Service) List(ctx context.Context, slug string) ([]RenderedView, error) {
	rows, err := s.Q.ListRenderedViews(ctx)
	if err != nil {
		return nil, err
	}
	out := []RenderedView{}
	for _, r := range rows {
		if slug != "" && r.Skill != slug {
			continue
		}
		n := len(out)
		if n == 0 || out[n-1].Skill != r.Skill || out[n-1].Name != r.Name {
			out = append(out, RenderedView{Skill: r.Skill, Name: r.Name, Kind: r.Kind, Widget: r.Item})
			n++
			out[n-1].Clock, out[n-1].Weather = s.use.shows(r.Skill, r.Name)
		}
		v := &out[n-1]
		if r.Size != "" && r.Tree != "" && r.Kind != scripthost.ViewPage {
			v.Sizes = append(v.Sizes, r.Size)
		}
		if r.Kind == scripthost.ViewWallet {
			v.Items = len(drawnKeys(r.Tree))
		}
		if r.Kind == scripthost.ViewPage && r.Size != "" {
			continue
		}
		v.RenderedAt, v.Error, v.ErrorAt = max(v.RenderedAt, r.RenderedAt), r.Error, r.ErrorAt
	}
	known := map[string]*skills.Skill{}
	for i := range out {
		v := &out[i]
		if v.Kind != scripthost.ViewWidget || s.Skills == nil {
			continue
		}
		sk, ok := known[v.Skill]
		if !ok {
			if got, err := s.Skills.Get(ctx, v.Skill); err == nil {
				sk = &got
			}
			known[v.Skill] = sk
		}
		if sk == nil {
			continue
		}
		v.Advice = needsUI(*sk, slices.DeleteFunc(slices.Clone(rows), func(r db.RenderedView) bool { return r.Skill != v.Skill || r.Name != v.Name }))
	}
	return out, nil
}

// TableRequest asks for a page of the table of a view. A row opens its child table by parent, the key of that row.
type TableRequest struct {
	Skill  string                `json:"skill" maxLength:"64"`
	View   string                `json:"view" maxLength:"64"`
	Size   string                `json:"size,omitempty" enum:"s,m,l,w" doc:"For a widget: the size it is shown in"`
	Item   string                `json:"item,omitempty" maxLength:"100" doc:"For a Wallet view the key of the item, for a page the id of the table"`
	Params string                `json:"params,omitempty" maxLength:"1024" doc:"For a page opened with params: them as k=v&k=v, sorted by key"`
	Parent any                   `json:"parent,omitempty" doc:"The key of the row whose child table is opened"`
	Search string                `json:"search,omitempty" maxLength:"200"`
	Filter []agentdata.RowFilter `json:"filter,omitempty" maxItems:"12"`
	Order  *agentdata.RowOrder   `json:"order,omitempty" doc:"Absent for the order of the view"`
	Limit  int                   `json:"limit,omitempty" minimum:"0" maximum:"200"`
	Offset int                   `json:"offset,omitempty" minimum:"0" maximum:"100000000"`
}

// TablePage is a page of a table and what can be done with it.
type TablePage struct {
	Title   string        `json:"title,omitempty"`
	Columns []TableColumn `json:"columns"`
	Rows    [][]any       `json:"rows" doc:"One value for each column"`
	Keys    []any         `json:"keys,omitempty" doc:"For each row the key it is picked or opened by; absent without one"`
	Opens   bool          `json:"opens,omitempty" doc:"Whether a row opens its child table"`
	Total   int64         `json:"total"`
	Search  bool          `json:"search,omitempty" doc:"Whether it can be searched"`
	Filter  []string      `json:"filter,omitempty" doc:"The columns it can be filtered by"`
}

func (s *Service) table(ctx context.Context, in TableRequest) (*Table, error) {
	rows, err := s.Q.ListSkillViews(ctx, in.Skill)
	if err != nil {
		return nil, err
	}
	var found *Table
	for _, r := range rows {
		if r.Name != in.View || r.Tables == "" {
			continue
		}
		if r.Kind == scripthost.ViewPage && r.Size != in.Params {
			continue
		}
		if r.Kind != scripthost.ViewWidget {
			var all map[string]*Table
			if json.Unmarshal([]byte(r.Tables), &all) == nil && all[in.Item] != nil {
				return all[in.Item], nil
			}
			continue
		}
		t := &Table{}
		if json.Unmarshal([]byte(r.Tables), t) == nil && (found == nil || r.Size == in.Size) {
			found = t
		}
	}
	if found == nil {
		return nil, ErrNotFound
	}
	return found, nil
}

// Page reads a page of the table a view named. The runner has no part in it.
func (s *Service) Page(ctx context.Context, in TableRequest) (TablePage, error) {
	t, err := s.table(ctx, in)
	if err != nil {
		return TablePage{}, err
	}
	if t.Skill != "" {
		if err := s.mayRead(ctx, in.Skill, in.View, t.Skill); err != nil {
			return TablePage{}, err
		}
	}
	q, cols, title, filter, key := t.query(nil), t.Columns, t.Title, t.Filter, t.Key != ""
	if in.Parent != nil {
		if t.Child == nil {
			return TablePage{}, ErrNotFound
		}
		switch in.Parent.(type) {
		case string, float64, bool:
		default:
			return TablePage{}, fmt.Errorf("%w: parent is the key of a row", ErrInvalid)
		}
		q, cols, title, filter, key = t.Child.query(in.Parent), t.Child.Columns, t.Child.Title, t.Child.Filter, false
	}
	for _, f := range in.Filter {
		if !slices.Contains(filter, f.Column) {
			return TablePage{}, fmt.Errorf("%w: the table is not filtered by %s", ErrInvalid, clip(f.Column))
		}
		q.Where = append(q.Where, f)
	}
	if in.Order != nil {
		if !slices.Contains(names(cols), in.Order.Column) {
			return TablePage{}, fmt.Errorf("%w: the table has no column %s", ErrInvalid, clip(in.Order.Column))
		}
		q.Order = append([]agentdata.RowOrder{*in.Order}, q.Order...)
	}
	q.Search, q.Limit, q.Offset = in.Search, in.Limit, in.Offset
	r, err := s.Data.Page(ctx, t.owner(in.Skill), t.File, q)
	if err != nil {
		return TablePage{}, err
	}
	out := TablePage{Title: title, Columns: cols, Opens: in.Parent == nil && t.Child != nil, Rows: [][]any{}, Total: r.Total, Search: len(q.SearchIn) > 0, Filter: filter}
	for _, row := range r.Rows {
		if key {
			out.Keys = append(out.Keys, row[len(cols)])
		}
		out.Rows = append(out.Rows, row[:len(cols)])
	}
	return out, nil
}

// mayRead asks again whether the owner still lets the view read another skill: the need may be gone since it was drawn.
func (s *Service) mayRead(ctx context.Context, slug, name, other string) error {
	sk, err := s.Skills.Get(ctx, slug)
	if errors.Is(err, skills.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	for _, f := range sk.Functions {
		if f.Name == name && f.View != nil && !f.WaitsOwner() && slices.Contains(f.ApprovedNeeds, skills.DBReadNeed+other) {
			return nil
		}
	}
	return ErrNotFound
}

func errHTTP(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound), errors.Is(err, agentdata.ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid), errors.Is(err, agentdata.ErrInvalid), errors.Is(err, agentdata.ErrTooLarge), errors.Is(err, agentdata.ErrFailed):
		return huma.Error422UnprocessableEntity(err.Error())
	}
	if errors.Is(err, agentdata.ErrDenied) {
		return huma.Error403Forbidden("the data of this skill may only be read")
	}
	return api.Err(err)
}

func Register(a *api.Server, s *Service) {
	tags := []string{"Skills"}
	api.Register(a, api.Scoped(huma.Operation{OperationID: "views-list", Method: http.MethodGet, Path: "/api/v1/views", Summary: "Widgets, pages and Wallet items that skills draw from their data, and whether they are fresh", Tags: tags}, "skills.read"),
		func(ctx context.Context, in *struct {
			Skill string `query:"skill" maxLength:"64"`
		},
		) (*struct{ Body []RenderedView }, error) {
			l, err := s.List(ctx, in.Skill)
			return &struct{ Body []RenderedView }{Body: l}, errHTTP(err)
		})
	api.Register(a, api.Scoped(huma.Operation{OperationID: "views-table", Method: http.MethodPost, Path: "/api/v1/views/table", Summary: "A page of the table a view names, searched and filtered by the server", Tags: tags}, "data.read"),
		func(ctx context.Context, in *struct{ Body TableRequest }) (*struct{ Body TablePage }, error) {
			p, err := s.Page(ctx, in.Body)
			return &struct{ Body TablePage }{Body: p}, errHTTP(err)
		})
	api.Register(a, api.Scoped(huma.Operation{OperationID: "views-config", Method: http.MethodGet, Path: "/api/v1/views/{skill}/config", Summary: "The settings of a skill's views", Tags: tags}, "data.read"),
		func(ctx context.Context, in *struct {
			Skill string `path:"skill" maxLength:"64"`
		},
		) (*struct{ Body ViewConfig }, error) {
			c, err := s.Config(ctx, in.Skill)
			return &struct{ Body ViewConfig }{Body: c}, errHTTP(err)
		})
	api.Register(a, api.Scoped(huma.Operation{OperationID: "views-config-set", Method: http.MethodPut, Path: "/api/v1/views/{skill}/config", Summary: "Change the settings of a skill's views (owner session only)", Tags: tags, MaxBodyBytes: 128 << 10}, "data.write"),
		func(ctx context.Context, in *struct {
			Skill string `path:"skill" maxLength:"64"`
			Body  struct {
				Values map[string]any `json:"values" maxProperties:"480" doc:"Settings by name; null takes one back to its default"`
			}
		},
		) (*struct{ Body ViewConfig }, error) {
			if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" {
				return nil, huma.Error403Forbidden("only the owner's own session can change it")
			}
			c, err := s.SetConfig(ctx, in.Skill, in.Body.Values)
			return &struct{ Body ViewConfig }{Body: c}, errHTTP(err)
		})
}

// Tables are the titles of the big tables of Wallet items: by skill, then by the key of the item.
func (s *Service) Tables(ctx context.Context) (map[string]map[string]Opens, error) {
	rows, err := s.Q.ListViewTables(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]Opens{}
	for _, r := range rows {
		add(out, r)
	}
	return out, nil
}

// Opens names the big table behind an item.
type Opens struct {
	View  string
	Title string
}

func add(out map[string]map[string]Opens, r db.ListViewTablesRow) {
	var all map[string]Table
	if json.Unmarshal([]byte(r.Tables), &all) != nil {
		return
	}
	if out[r.Skill] == nil {
		out[r.Skill] = map[string]Opens{}
	}
	for k, t := range all {
		out[r.Skill][k] = Opens{View: r.Name, Title: t.Title}
	}
}
