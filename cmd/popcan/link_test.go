package main

import (
	"bytes"
	"database/sql"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	_ "github.com/popcan-app/popcan/internal/auth/authtest"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
)

func contents(t *testing.T, sqldb *sql.DB) map[string]string {
	t.Helper()
	rows, err := sqldb.QueryContext(t.Context(), `SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, n := range names {
		rows, err := sqldb.QueryContext(t.Context(), `SELECT * FROM "`+n+`"`)
		if err != nil {
			continue
		}
		cols, _ := rows.Columns()
		var b strings.Builder
		for rows.Next() {
			vals := make([]any, len(cols))
			for i := range vals {
				vals[i] = new(any)
			}
			if err := rows.Scan(vals...); err != nil {
				t.Fatal(err)
			}
			for _, v := range vals {
				fmt.Fprintf(&b, "%v|", *v.(*any))
			}
			b.WriteByte('\n')
		}
		_ = rows.Close()
		out[n] = b.String()
	}
	return out
}

func owner(t *testing.T, a *auth.Service) {
	t.Helper()
	tok, err := a.NewSetupToken(t.Context(), auth.PurposeSetup, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Setup(t.Context(), tok, "Owner", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
}

func TestALinkThatCouldNotWorkIsRefused(t *testing.T) {
	data := t.TempDir()
	t.Setenv(config.EnvData, data)
	st, err := store.Open(t.Context(), filepath.Join(data, "popcan.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	refused := func(purpose, other string) {
		t.Helper()
		before := contents(t, st.DB)
		var out, errb bytes.Buffer
		if err := run(t.Context(), []string{purpose + "-link"}, &out, &errb); err == nil || !strings.Contains(err.Error(), "popcan "+other+"-link") {
			t.Errorf("%s-link answered %v", purpose, err)
		}
		if out.Len() != 0 || !maps.Equal(before, contents(t, st.DB)) {
			t.Errorf("%s-link made a link", purpose)
		}
	}
	refused(auth.PurposeRecover, auth.PurposeSetup)
	owner(t, auth.New(st.Q, time.Now))
	refused(auth.PurposeSetup, auth.PurposeRecover)
}

func TestLinkCommandsLeaveARunningServerAlone(t *testing.T) {
	data := t.TempDir()
	t.Setenv(config.EnvData, data)
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(data, "popcan.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO backup_items (id, thing, trigger, status, created_at, parts, contents) VALUES ('b1', 'popcan', 'manual', 'running', 1, '[]', '[]')`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at) VALUES ('server.origin', 'https://panel.example', 1)`); err != nil {
		t.Fatal(err)
	}
	a := auth.New(st.Q, time.Now)
	for _, purpose := range []string{auth.PurposeSetup, auth.PurposeRecover} {
		if purpose == auth.PurposeRecover {
			owner(t, a)
		}
		before := contents(t, st.DB)
		var out, errb bytes.Buffer
		if err := run(ctx, []string{purpose + "-link"}, &out, &errb); err != nil {
			t.Fatal(err)
		}
		after := contents(t, st.DB)
		if before["setup_tokens"] == after["setup_tokens"] {
			t.Fatal("no token was stored")
		}
		delete(before, "setup_tokens")
		delete(after, "setup_tokens")
		if !maps.Equal(before, after) {
			for n := range after {
				if before[n] != after[n] {
					t.Errorf("%s-link wrote to %s", purpose, n)
				}
			}
		}
		link := regexp.MustCompile(`https://panel\.example/` + purpose + `#(pcu_[A-Za-z0-9_-]+)`).FindStringSubmatch(out.String())
		if link == nil {
			t.Fatal("no link")
		}
		if err := a.CheckSetupToken(ctx, purpose, link[1]); err != nil {
			t.Fatal(err)
		}
		if errb.Len() != 0 {
			t.Errorf("%s-link logged something, so more than the database was opened", purpose)
		}
	}
	files, err := os.ReadDir(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if !slices.Contains([]string{"popcan.db", "popcan.db-wal", "popcan.db-shm"}, f.Name()) {
			t.Errorf("a link command made %s", f.Name())
		}
	}
}
