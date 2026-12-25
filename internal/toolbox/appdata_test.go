package toolbox_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/toolbox"
)

type fakeAppData struct {
	last        []any
	lastProfile int
}

func (f *fakeAppData) Query(_ context.Context, _ string, profile int, db, sql string, args []any, limit int) (agenttools.AppRows, error) {
	f.lastProfile = profile
	f.last = []any{db, sql, args, limit}
	rows := agenttools.AppRows{DB: db, Columns: []string{"title"}, Summary: "summary"}
	for range 300 {
		rows.Rows = append(rows.Rows, []any{strings.Repeat("x", 500)})
	}
	return rows, nil
}

func (f *fakeAppData) Summary(_ context.Context, _ string, profile int) (string, error) {
	f.lastProfile = profile
	return "com.example.notes — 1 SQLite (live)", nil
}

func (f *fakeAppData) Grep(_ context.Context, _ string, profile int, value, _ string) ([]agenttools.AppHit, error) {
	f.lastProfile = profile
	return []agenttools.AppHit{{DB: "data/databases/notes.db", Table: "notes", Column: "title", Rowid: 1, Context: value}}, nil
}

func (f *fakeAppData) Diff(_ context.Context, _ string, profile int, since string) (agenttools.AppDiff, error) {
	f.lastProfile = profile
	return agenttools.AppDiff{Mark: "mk2", Since: since, Changes: []agenttools.AppTableChange{}}, nil
}

func TestAppDataTools(t *testing.T) {
	t.Parallel()
	fa := &fakeAppData{}
	box, err := toolbox.Default(toolbox.Deps{AppData: fa})
	if err != nil {
		t.Fatal(err)
	}
	agent := toolbox.Caller{Kind: "agent", ID: "builtin", Can: scopes("devices.read")}
	listed := func(groups ...string) map[string]bool {
		out := map[string]bool{}
		for _, tl := range box.List(agent, groups...) {
			out[tl.Name] = true
		}
		return out
	}
	if base := listed(); !base["appdata_query"] || base["appdata_grep"] || base["appdata_diff"] {
		t.Fatalf("base set: %v", base)
	}
	if all := listed(toolbox.GroupSkill); !all["appdata_grep"] || !all["appdata_diff"] {
		t.Fatalf("skill group: %v", all)
	}
	ctx := t.Context()
	for _, tc := range []struct {
		tool, args, want string
		err              bool
	}{
		{"appdata_query", `{"app":"com.example.notes"}`, "1 SQLite", false},
		{"appdata_query", `{"app":"com.example.notes","sql":"select 1"}`, "", true},
		{"appdata_query", `{"app":"com.example.notes","db":"notes.db","sql":"select title from notes where id = ?","args":["1"],"limit":300}`, "", true},
		{"appdata_query", `{"app":"com.example.notes","profile":10,"db":"notes.db","sql":"select title from notes where id = ?","args":["1"]}`, `"truncated":true`, false},
		{"appdata_grep", `{"app":"com.example.notes","value":"Basil"}`, `"context":"Basil"`, false},
		{"appdata_diff", `{"app":"com.example.notes","since":"mk1"}`, `"mark":"mk2"`, false},
		{"appdata_query", `{"app":"com.example.notes","profile":1000}`, "", true},
	} {
		res, err := box.Call(ctx, agent, tc.tool, json.RawMessage(tc.args))
		if tc.err {
			if err == nil {
				t.Errorf("%s %s: want an error", tc.tool, tc.args)
			}
			continue
		}
		if err != nil || !strings.Contains(res.Text, tc.want) {
			t.Errorf("%s %s: %.200s %v", tc.tool, tc.args, res.Text, err)
		}
		if tc.tool == "appdata_query" && len(res.Text) > 9<<10 {
			t.Errorf("answer of %d bytes", len(res.Text))
		}
	}
	if fa.last[0] != "notes.db" || fa.last[3] != 0 {
		t.Fatalf("%v", fa.last)
	}
}
