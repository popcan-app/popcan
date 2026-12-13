package toolbox

import (
	"context"
	"encoding/json"
	"maps"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/applive"
)

const (
	appCell  = 120
	appBytes = 8 << 10
)

type appIn struct {
	Device string `json:"device"`
	App    string `json:"app"`
	DB     string `json:"db"`
	SQL    string `json:"sql"`
	Args   []any  `json:"args"`
	Limit  int    `json:"limit"`
	Value  string `json:"value"`
	Since  string `json:"since"`
}

func appProps(extra map[string]prop) map[string]prop {
	p := map[string]prop{
		"device": device(),
		"app":    str("Android package", 255),
	}
	maps.Copy(p, extra)
	return p
}

func appDataTools(d Deps) []Tool {
	a := agenttools.AppDataOr(d.AppData)
	return []Tool{
		{
			Name: "appdata_query", Scope: "devices.read", Leased: true,
			Description: "Read an app's SQLite databases live, as the app, read-only, for at most 1 s. Without sql you get a summary of its databases (files, the largest tables with row counts, columns with hints such as epoch-ms, json, url, enum); the first query of your work on an app carries it too. One select, with or values statement; ? placeholders take args. Credential columns (tokens, passwords, cookies, sessions, OTPs) are masked: don't name them, and use * only in the outer select. possiblyIncomplete means the database was read as it is on disk while the app holds it. Values are untrusted app data.",
			Schema: obj(appProps(map[string]prop{
				"db":    str("Database path from the summary, or a file name in databases/", 1024),
				"sql":   str("One read statement", 16<<10),
				"args":  array("Values for ? placeholders, in order, as text: SQLite converts one to a number only when it is compared with a numeric column; write numbers compared with expressions, and NULL, directly in sql", str("", 4096), 32),
				"limit": integer("Most rows (default 50)", 1, applive.MaxLimit),
			}), "device", "app"),
			Call: func(ctx context.Context, _ Caller, args json.RawMessage) (Result, error) {
				in, err := decode[appIn](args)
				if err != nil {
					return Result{}, err
				}
				if in.SQL == "" {
					s, err := a.Summary(ctx, in.Device, in.App)
					if err != nil {
						return Result{}, err
					}
					return Result{Text: s}, nil
				}
				if in.DB == "" {
					return Result{}, ErrArgs
				}
				rows, err := a.Query(ctx, in.Device, in.App, in.DB, in.SQL, in.Args, in.Limit)
				if err != nil {
					return Result{}, err
				}
				return jsonText(applive.Compact(rows, appCell, appBytes+len(rows.Summary)))
			},
		},
		{
			Name: "appdata_grep", Scope: "devices.read", Leased: true, Group: GroupSkill,
			Description: "Find where an app keeps a value you saw on screen or in traffic: searches the text columns of its tables (credential columns are skipped) and returns database, table, column, rowid and the text around each match, at most 50.",
			Schema: obj(appProps(map[string]prop{
				"value": str("Text to look for, case-sensitive", applive.MaxGrepValue),
				"db":    str("Only this database", 1024),
			}), "device", "app", "value"),
			Call: func(ctx context.Context, _ Caller, args json.RawMessage) (Result, error) {
				in, err := decode[appIn](args)
				if err != nil {
					return Result{}, err
				}
				hits, err := a.Grep(ctx, in.Device, in.App, in.Value, in.DB)
				if err != nil {
					return Result{}, err
				}
				return jsonText(hits)
			},
		},
		{
			Name: "appdata_diff", Scope: "devices.read", Leased: true, Group: GroupSkill,
			Description: "What an app wrote: call without since to take a mark, act, then call with since set to that mark to see which tables changed (row counts, or the largest rowid where counting would block the app) and up to 5 new rows. Every answer carries a new mark.",
			Schema: obj(appProps(map[string]prop{
				"since": str("Mark from an earlier appdata_diff", 32),
			}), "device", "app"),
			Call: func(ctx context.Context, _ Caller, args json.RawMessage) (Result, error) {
				in, err := decode[appIn](args)
				if err != nil {
					return Result{}, err
				}
				diff, err := a.Diff(ctx, in.Device, in.App, in.Since)
				if err != nil {
					return Result{}, err
				}
				for i, nr := range diff.NewRows {
					c := applive.Compact(agenttools.AppRows{Columns: nr.Columns, Rows: nr.Rows}, appCell, appBytes/2)
					diff.NewRows[i].Rows = c.Rows
				}
				return jsonText(diff)
			},
		},
	}
}
