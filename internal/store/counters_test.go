package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
)

type planned struct {
	*sql.DB
	t     testing.TB
	plans []string
}

func (p *planned) explain(ctx context.Context, q string, args []any) {
	rows, err := p.DB.QueryContext(ctx, "EXPLAIN QUERY PLAN "+q, args...)
	if err != nil {
		p.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			p.t.Fatal(err)
		}
		p.plans = append(p.plans, detail)
	}
	if err := rows.Err(); err != nil {
		p.t.Fatal(err)
	}
}

func (p *planned) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	p.explain(ctx, q, args)
	return p.DB.QueryContext(ctx, q, args...)
}

func (p *planned) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	p.explain(ctx, q, args)
	return p.DB.QueryRowContext(ctx, q, args...)
}

// counted has rows of which few are unread: 5 notifications, 3 questions, 7 mails, 2 with codes, 4 threads.
func counted(t testing.TB, rows int) *Store {
	t.Helper()
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	for _, q := range []string{
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < %[1]d)
		 INSERT INTO inbox_items (id, kind, source, sender, sender_key, title, created_at, read_at, status, reply)
		 SELECT 'i' || i, CASE WHEN i <= 5 THEN 'notification' ELSE 'info' END, 'app', 'a', 'app:a' || (i %% 2), 't', i, CASE WHEN i <= 5 THEN 0 ELSE 1 END,
		   CASE WHEN i BETWEEN 6 AND 7 THEN 'pending' ELSE 'open' END, i = 8 FROM n`,
		`INSERT INTO mail_accounts (id, kind, name, address, created_at, updated_at) VALUES ('m', 'local', 'm', 'm@a.example', 1, 1)`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < %[1]d)
		 INSERT INTO mail_messages (id, account_id, folder, unread, code, at, created_at) SELECT 'm' || i, 'm', 'inbox', i <= 7, CASE WHEN i <= 2 THEN '1' ELSE '' END, i, i FROM n`,
		`INSERT INTO tel_accounts (id, provider, name, hook_id, created_at) VALUES ('a', 'p', 'a', 'h', 1)`,
		`INSERT INTO tel_lines (id, account_id, number, label, created_at) VALUES ('l', 'a', '1', 'l', 1)`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < %[1]d)
		 INSERT INTO tel_threads (id, line_id, peer, last_at, unread) SELECT 't' || i, 'l', i, i, CASE WHEN i <= 4 THEN 2 ELSE 0 END FROM n`,
	} {
		if strings.Contains(q, "%[1]d") {
			q = fmt.Sprintf(q, rows)
		}
		if _, err := s.DB.ExecContext(t.Context(), q); err != nil {
			t.Fatal(q, err)
		}
	}
	return s
}

func TestTheCountersReadOnlyWhatTheyCount(t *testing.T) {
	s := counted(t, 1000)
	for name, c := range map[string]struct {
		run  func(*db.Queries) (string, error)
		want string
	}{
		"inbox": {func(q *db.Queries) (string, error) {
			c, err := q.InboxCounts(t.Context())
			return fmt.Sprint(c.Unread, c.Needs), err
		}, "5 3"},
		"apps": {func(q *db.Queries) (string, error) { r, err := q.AppUnread(t.Context()); return fmt.Sprint(r), err }, "[{app:a0 2} {app:a1 3}]"},
		"mail": {func(q *db.Queries) (string, error) {
			r, err := q.MailUnreadByAccount(t.Context())
			return fmt.Sprint(r), err
		}, "[{m 7}]"},
		"codes": {func(q *db.Queries) (string, error) {
			n, err := q.MailCodeCount(t.Context())
			return strconv.FormatInt(n, 10), err
		}, "2"},
		"tel": {func(q *db.Queries) (string, error) {
			n, err := q.TelUnread(t.Context())
			return strconv.FormatInt(n, 10), err
		}, "8"},
	} {
		p := &planned{DB: s.DB, t: t}
		got, err := c.run(db.New(p))
		if err != nil || got != c.want {
			t.Errorf("%s: %s, want %s, %v", name, got, c.want, err)
		}
		t.Logf("%s: %s", name, strings.Join(p.plans, "; "))
		for _, step := range p.plans {
			if strings.HasPrefix(step, "SCAN CONSTANT") || strings.HasPrefix(step, "SCALAR") {
				continue
			}
			if !strings.Contains(step, "COVERING INDEX") || !strings.Contains(step, "_unread") && !strings.Contains(step, "_needs") && !strings.Contains(step, "_codes") {
				t.Errorf("%s reads more than it counts: %s", name, step)
			}
		}
	}
}

func BenchmarkCounters(b *testing.B) {
	s := counted(b, 20000)
	for b.Loop() {
		_, e1 := s.Q.InboxCounts(b.Context())
		_, e2 := s.Q.MailUnreadByAccount(b.Context())
		_, e3 := s.Q.TelUnread(b.Context())
		if e1 != nil || e2 != nil || e3 != nil {
			b.Fatal(e1, e2, e3)
		}
	}
}
