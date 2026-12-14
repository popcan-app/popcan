package applive

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

var ErrMark = errors.New("applive: unknown or expired mark; call without one to take a new mark")

const (
	MaxHits        = 50
	MaxGrepValue   = 200
	grepPerTable   = 5
	grepQueries    = 40
	grepContext    = 80
	MaxNewRows     = 5
	maxDiffTables  = 50
	maxDiffDBs     = 8
	textAffinities = "CHAR CLOB TEXT JSON"
)

func textual(c column) bool {
	if c.typ == "" {
		return true
	}
	up := strings.ToUpper(c.typ)
	for a := range strings.FieldsSeq(textAffinities) {
		if strings.Contains(up, a) {
			return true
		}
	}
	return false
}

func around(s, v string) string {
	i := strings.Index(s, v)
	if i < 0 {
		return cutRunes(s, grepContext*2)
	}
	from, to := max(0, i-grepContext), min(len(s), i+len(v)+grepContext)
	for from > 0 && !utf8Start(s[from]) {
		from--
	}
	for to < len(s) && !utf8Start(s[to]) {
		to++
	}
	return s[from:to]
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// Grep looks for value in the text columns of the app's tables (one database or all),
// skipping credential columns, and returns at most MaxHits places.
func (s *Service) Grep(ctx context.Context, pkg string, user int, value, db string) ([]Hit, error) {
	if !deviceapi.ValidPackage(pkg) || !deviceapi.ValidProfileUser(user) || value == "" || len(value) > MaxGrepValue || strings.ContainsRune(value, 0) {
		return nil, ErrInvalid
	}
	lit, err := literal(value)
	if err != nil {
		return nil, err
	}
	dbs, err := s.databases(ctx, pkg, user)
	if err != nil {
		return nil, err
	}
	if db != "" {
		d, err := resolve(dbs, db)
		if err != nil {
			return nil, err
		}
		dbs = []deviceapi.AppDatabase{d}
	}
	hits := []Hit{}
	queries := 0
	for _, d := range dbs {
		sc, err := s.schema(ctx, pkg, user, d)
		if err != nil {
			continue
		}
		shown, _ := visible(sc)
		for _, t := range shown {
			if t.noRowid || t.virtual {
				continue
			}
			var cols []string
			for _, c := range t.cols {
				if textual(c) && !Sensitive(c.name) {
					cols = append(cols, c.name)
				}
			}
			if len(cols) == 0 {
				continue
			}
			if queries >= grepQueries || len(hits) >= MaxHits {
				return hits, nil
			}
			queries++
			sel := make([]string, len(cols))
			where := make([]string, len(cols))
			for i, c := range cols {
				sel[i] = quote(c)
				where[i] = "instr(" + quote(c) + ", " + lit + ") > 0"
			}
			q := "select rowid, " + strings.Join(sel, ", ") + " from " + quote(t.name) + " where " + strings.Join(where, " or ") + " limit " + strconv.Itoa(grepPerTable)
			res, err := s.run(ctx, pkg, user, d.Path, q, grepPerTable)
			if err != nil {
				continue
			}
			for _, r := range res.Rows {
				for i, c := range cols {
					if i+1 >= len(r) || len(hits) >= MaxHits {
						break
					}
					if v := str(r[i+1]); strings.Contains(v, value) {
						hits = append(hits, Hit{DB: d.Path, Table: t.name, Column: c, Rowid: num(r[0]), Context: around(v, value)})
					}
				}
			}
		}
	}
	return hits, nil
}

type tableState struct {
	count    int64
	maxRowid int64
	rowid    bool
}

type mark struct {
	pkg    string
	user   int
	at     time.Time
	tables map[string]tableState
}

func (s *Service) snapshot(ctx context.Context, pkg string, user int) (map[string]tableState, map[string]deviceapi.AppDatabase, error) {
	dbs, err := s.databases(ctx, pkg, user)
	if err != nil {
		return nil, nil, err
	}
	out := map[string]tableState{}
	byPath := map[string]deviceapi.AppDatabase{}
	for i, d := range dbs {
		if i >= maxDiffDBs {
			break
		}
		byPath[d.Path] = d
		sc, err := s.schema(ctx, pkg, user, d)
		if err != nil {
			continue
		}
		shown, _ := visible(sc)
		var parts []string
		for _, t := range shown {
			if t.virtual || len(parts) >= maxDiffTables {
				continue
			}
			r, n := "null", "null"
			if !t.noRowid {
				r = "(select max(rowid) from " + quote(t.name) + ")"
			}
			if d.WAL {
				n = "(select count(*) from " + quote(t.name) + ")"
			}
			parts = append(parts, "select "+sqlString(t.name)+", "+r+", "+n)
		}
		if len(parts) == 0 {
			continue
		}
		res, err := s.run(ctx, pkg, user, d.Path, strings.Join(parts, " union all "), MaxLimit)
		if err != nil {
			continue
		}
		for _, r := range res.Rows {
			if len(r) < 3 {
				continue
			}
			st := tableState{count: -1, rowid: r[1] != nil}
			st.maxRowid = num(r[1])
			if r[2] != nil {
				st.count = num(r[2])
			}
			out[d.Path+"\x00"+str(r[0])] = st
		}
	}
	return out, byPath, nil
}

// Diff takes a mark of the app's tables (row counts on WAL databases, the largest rowid
// everywhere) and, given an earlier mark, reports the tables that changed and at most
// MaxNewRows rows added since, with credential columns masked.
func (s *Service) Diff(ctx context.Context, pkg string, user int, since string) (Diff, error) {
	if !deviceapi.ValidPackage(pkg) || !deviceapi.ValidProfileUser(user) {
		return Diff{}, ErrInvalid
	}
	now := s.o.Now()
	var old mark
	if since != "" {
		s.mu.Lock()
		m, ok := s.marks[since]
		s.mu.Unlock()
		if !ok || m.pkg != pkg || m.user != user || now.Sub(m.at) > s.o.CacheFor {
			return Diff{}, ErrMark
		}
		old = m
	}
	cur, dbs, err := s.snapshot(ctx, pkg, user)
	if err != nil {
		return Diff{}, err
	}
	s.mu.Lock()
	s.nextMk++
	id := "mk" + strconv.Itoa(s.nextMk)
	if len(s.marks) >= s.o.MaxMarks {
		oldest := ""
		for k, m := range s.marks {
			if oldest == "" || m.at.Before(s.marks[oldest].at) || m.at.Equal(s.marks[oldest].at) && k < oldest {
				oldest = k
			}
		}
		delete(s.marks, oldest)
	}
	s.marks[id] = mark{pkg: pkg, user: user, at: now, tables: cur}
	s.mu.Unlock()
	out := Diff{Mark: id, Since: since, Changes: []TableChange{}}
	if since == "" {
		return out, nil
	}
	for _, key := range sortedKeys(cur) {
		st := cur[key]
		db, name, _ := strings.Cut(key, "\x00")
		prev, had := old.tables[key]
		if !had {
			prev = tableState{count: 0, rowid: st.rowid}
		}
		ch := TableChange{DB: db, Table: name}
		switch {
		case st.count >= 0 && prev.count >= 0:
			ch.Before, ch.After, ch.Counted = prev.count, st.count, true
		case st.rowid:
			ch.Before, ch.After = prev.maxRowid, st.maxRowid
		default:
			continue
		}
		if ch.Before == ch.After && st.maxRowid == prev.maxRowid {
			continue
		}
		out.Changes = append(out.Changes, ch)
		left := MaxNewRows
		for _, nr := range out.NewRows {
			left -= len(nr.Rows)
		}
		if left <= 0 || !st.rowid || st.maxRowid <= prev.maxRowid {
			continue
		}
		res, err := s.run(ctx, pkg, user, dbs[db].Path, "select * from "+quote(name)+" where rowid > "+itoa(prev.maxRowid)+" order by rowid limit "+strconv.Itoa(left), left)
		if err != nil || len(res.Rows) == 0 {
			continue
		}
		nr := NewRows{DB: db, Table: name, Columns: res.Columns, Rows: res.Rows}
		nr.Masked = maskRows(nr.Columns, nr.Rows)
		out.NewRows = append(out.NewRows, nr)
	}
	return out, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
