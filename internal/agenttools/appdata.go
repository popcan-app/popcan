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
	Query(ctx context.Context, device, pkg, db, sql string, args []any, limit int) (AppRows, error)
	Summary(ctx context.Context, device, pkg string) (string, error)
	Grep(ctx context.Context, device, pkg, value, db string) ([]AppHit, error)
	Diff(ctx context.Context, device, pkg, since string) (AppDiff, error)
}

func AppDataOr(a AppData) AppData {
	if a == nil {
		return unavailable{}
	}
	return a
}

func (unavailable) Query(context.Context, string, string, string, string, []any, int) (AppRows, error) {
	return AppRows{}, ErrUnavailable
}

func (unavailable) Summary(context.Context, string, string) (string, error) {
	return "", ErrUnavailable
}

func (unavailable) Grep(context.Context, string, string, string, string) ([]AppHit, error) {
	return nil, ErrUnavailable
}

func (unavailable) Diff(context.Context, string, string, string) (AppDiff, error) {
	return AppDiff{}, ErrUnavailable
}
