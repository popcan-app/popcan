package agentdata_test

import (
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
)

func TestFindReadsEveryColumnOfEveryFile(t *testing.T) {
	s := store(t)
	ctx := t.Context()
	for _, q := range []struct {
		file, sql string
		args      []any
	}{
		{"docs", `CREATE TABLE "my ""docs""" (id INTEGER PRIMARY KEY, asset TEXT, note TEXT)`, nil},
		{"docs", `INSERT INTO "my ""docs""" (asset, note) VALUES (?, ?), (?, ?), (NULL, ?)`, []any{"asset:a", "plain", "x", "see asset:b and asset:c", "none"}},
		{"other", `CREATE TABLE pics (data BLOB)`, nil},
		{"other", `INSERT INTO pics VALUES (CAST(? AS BLOB))`, []any{"asset:d"}},
	} {
		if _, err := s.Exec(ctx, skill, q.file, q.sql, q.args, agentdata.ModeWrite); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	if err := s.Find(ctx, skill, "asset:", func(v string) { got = append(got, v) }); err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"asset:a", "asset:d", "see asset:b and asset:c"}) {
		t.Fatalf("%q", got)
	}
	if err := s.Find(ctx, agentdata.Owner{Kind: "skill", ID: "nobody"}, "asset:", func(string) { t.Fatal("found") }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Exec(ctx, skill, "docs", `INSERT INTO "my ""docs""" (asset) VALUES ('asset:e')`, nil, agentdata.ModeWrite); err != nil {
		t.Fatal(err)
	}
}
