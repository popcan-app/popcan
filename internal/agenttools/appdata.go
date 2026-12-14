package agenttools

import "context"

type AppRows struct {
	DB                 string   `json:"db"`
	Columns            []string `json:"columns"`
	Rows               [][]any  `json:"rows"`
	Truncated          bool     `json:"truncated,omitempty"`
	PossiblyIncomplete bool     `json:"possiblyIncomplete,omitempty"`
	Masked             []string `json:"masked,omitempty"`
	Summary            string   `json:"summary,omitempty"`
}

type AppHit struct {
	DB      string `json:"db"`
	Table   string `json:"table"`
	Column  string `json:"column"`
	Rowid   int64  `json:"rowid"`
	Context string `json:"context"`
}

type AppTableChange struct {
	DB      string `json:"db"`
	Table   string `json:"table"`
	Before  int64  `json:"before"`
	After   int64  `json:"after"`
	Counted bool   `json:"counted"`
}

type AppNewRows struct {
	DB      string   `json:"db"`
	Table   string   `json:"table"`
	Columns []string `json:"columns"`
	Rows    [][]any  `json:"rows"`
	Masked  []string `json:"masked,omitempty"`
}

type AppDiff struct {
	Mark    string           `json:"mark"`
	Since   string           `json:"since,omitempty"`
	Changes []AppTableChange `json:"changes"`
	NewRows []AppNewRows     `json:"newRows,omitempty"`
}

type AppData interface {
	Query(ctx context.Context, pkg string, profile int, db, sql string, args []any, limit int) (AppRows, error)
	Summary(ctx context.Context, pkg string, profile int) (string, error)
	Grep(ctx context.Context, pkg string, profile int, value, db string) ([]AppHit, error)
	Diff(ctx context.Context, pkg string, profile int, since string) (AppDiff, error)
}

func AppDataOr(a AppData) AppData {
	if a == nil {
		return unavailable{errNoAppData}
	}
	return a
}

func (u unavailable) Query(context.Context, string, int, string, string, []any, int) (AppRows, error) {
	return AppRows{}, u.err
}

func (u unavailable) Summary(context.Context, string, int) (string, error) {
	return "", u.err
}

func (u unavailable) Grep(context.Context, string, int, string, string) ([]AppHit, error) {
	return nil, u.err
}

func (u unavailable) Diff(context.Context, string, int, string) (AppDiff, error) {
	return AppDiff{}, u.err
}
