package applive

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const (
	MaxSummary     = 1536
	summaryDBs     = 4
	summaryTables  = 8
	summaryColumns = 6
	sampleRows     = 20
	maxTablesQuery = 50
)

var libraryDBs = []string{"workmanager", "androidx.work", "firebase", "google_app_measurement", "datatransport", "crashlytics", "com.google.android.gms"}

var hiddenTables = map[string]bool{"android_metadata": true, "room_master_table": true, "room_table_modification_log": true}

func libraryDB(p string) bool {
	l := lower(path.Base(p))
	for _, s := range libraryDBs {
		if strings.Contains(l, s) {
			return true
		}
	}
	return false
}

type count struct {
	n      int64
	known  bool
	approx bool
}

type dbView struct {
	db         deviceapi.AppDatabase
	unreadable bool
	room       bool
	tables     []tableView
	hidden     []string
}

type tableView struct {
	t     table
	count count
	hints map[string]string
}

func quote(id string) string { return `"` + strings.ReplaceAll(id, `"`, `""`) + `"` }

func sqlString(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func visible(sc schema) (shown []table, hidden []string) {
	var virtual []string
	for _, t := range sc.tables {
		if t.virtual {
			virtual = append(virtual, t.name+"_")
		}
	}
	for _, t := range sc.tables {
		shadow := slices.ContainsFunc(virtual, func(p string) bool { return strings.HasPrefix(t.name, p) })
		if hiddenTables[t.name] || shadow || t.view {
			if !t.view {
				hidden = append(hidden, t.name)
			}
			continue
		}
		shown = append(shown, t)
	}
	return shown, hidden
}

func (s *Service) counts(ctx context.Context, pkg string, user int, d deviceapi.AppDatabase, tables []table) map[string]count {
	out := map[string]count{}
	if d.WAL {
		var parts []string
		for _, t := range tables {
			if t.virtual || len(parts) >= maxTablesQuery {
				continue
			}
			parts = append(parts, "select "+sqlString(t.name)+", count(*) from "+quote(t.name))
		}
		if len(parts) == 0 {
			return out
		}
		res, err := s.run(ctx, pkg, user, d.Path, strings.Join(parts, " union all "), MaxLimit)
		if err == nil {
			for _, r := range res.Rows {
				if len(r) >= 2 {
					out[str(r[0])] = count{n: num(r[1]), known: true}
				}
			}
		}
		return out
	}
	res, err := s.run(ctx, pkg, user, d.Path, "select tbl, stat from sqlite_stat1", MaxLimit)
	if err != nil {
		return out
	}
	for _, r := range res.Rows {
		if len(r) < 2 {
			continue
		}
		name := str(r[0])
		if _, seen := out[name]; seen {
			continue
		}
		first, _, _ := strings.Cut(str(r[1]), " ")
		if n, err := strconv.ParseInt(first, 10, 64); err == nil {
			out[name] = count{n: n, known: true, approx: true}
		}
	}
	return out
}

func (s *Service) sample(ctx context.Context, pkg string, user int, db string, t table) map[string]string {
	var cols []column
	for _, c := range t.cols {
		if !Sensitive(c.name) && len(cols) < summaryColumns {
			cols = append(cols, c)
		}
	}
	if len(cols) == 0 {
		return nil
	}
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = quote(c.name)
	}
	res, err := s.run(ctx, pkg, user, db, "select "+strings.Join(names, ", ")+" from "+quote(t.name)+" limit "+strconv.Itoa(sampleRows), sampleRows)
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for i, c := range cols {
		var vals []any
		for _, r := range res.Rows {
			if i < len(r) && r[i] != nil {
				vals = append(vals, r[i])
			}
		}
		if h := hint(c.name, vals); h != "" {
			out[c.name] = h
		}
	}
	return out
}

func timeName(n string) bool {
	l := lower(n)
	for _, s := range []string{"time", "date", "_at", "until", "expire", "created", "updated", "ts"} {
		if strings.Contains(l, s) {
			return true
		}
	}
	return false
}

func hint(name string, vals []any) string {
	if len(vals) == 0 {
		return ""
	}
	ints, bools, ms, secs, urls, jsons := 0, 0, 0, 0, 0, 0
	distinct := map[string]bool{}
	short := true
	for _, v := range vals {
		switch x := v.(type) {
		case json.Number:
			n, err := x.Int64()
			if err != nil {
				continue
			}
			ints++
			if n == 0 || n == 1 {
				bools++
			}
			if n >= 1e12 && n < 1e13 {
				ms++
			}
			if n >= 1e9 && n < 1e10 {
				secs++
			}
		case string:
			if strings.HasPrefix(x, "https://") || strings.HasPrefix(x, "http://") {
				urls++
			}
			if t := strings.TrimSpace(x); (strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")) && json.Valid([]byte(t)) {
				jsons++
			}
			if len(x) > 16 || x == "" || strings.ContainsAny(x, "|\n") {
				short = false
			}
			distinct[x] = true
		}
	}
	n := len(vals)
	switch {
	case ints == n && ms == n:
		return "epoch-ms"
	case ints == n && secs == n && timeName(name):
		return "epoch-s"
	case ints == n && bools == n && n >= 2:
		return "bool"
	case urls == n:
		return "url"
	case jsons == n:
		return "json"
	case short && countNonStrings(vals) == 0 && len(distinct) <= 5 && len(distinct) < n && n >= 3:
		keys := make([]string, 0, len(distinct))
		for k := range distinct {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		return "enum(" + strings.Join(keys, "|") + ")"
	}
	return ""
}

func countNonStrings(vals []any) int {
	n := 0
	for _, v := range vals {
		if _, ok := v.(string); !ok {
			n++
		}
	}
	return n
}

func human(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1fGB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1fMB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%dKB", n>>10)
	}
	return fmt.Sprintf("%dB", n)
}

func (c count) String() string {
	switch {
	case !c.known:
		return "~?"
	case c.approx:
		return "~" + itoa(c.n)
	}
	return itoa(c.n)
}

// Summary describes the app's databases in at most MaxSummary bytes: files, the largest
// tables with their row counts, columns with type hints from a few rows. Credential
// columns are marked and never sampled. It is cached while the files keep their size and
// time, for at most CacheFor.
func (s *Service) Summary(ctx context.Context, pkg string, user int) (string, error) {
	if !deviceapi.ValidPackage(pkg) || !deviceapi.ValidProfileUser(user) {
		return "", ErrInvalid
	}
	dbs, err := s.databases(ctx, pkg, user)
	if err != nil {
		return "", err
	}
	parts := []string{pkg, itoa(int64(user))}
	for _, d := range dbs {
		parts = append(parts, d.Path, itoa(d.Size), itoa(d.Mtime))
	}
	key := strings.Join(parts, "\x00")
	now := s.o.Now()
	s.mu.Lock()
	if c, ok := s.sums[key]; ok && now.Sub(c.at) < s.o.CacheFor {
		s.mu.Unlock()
		return c.v, nil
	}
	s.mu.Unlock()
	views, hidden := s.collect(ctx, pkg, user, dbs)
	out := render(pkg, len(dbs), views, hidden)
	s.mu.Lock()
	putCapped(s.sums, key, cached[string]{out, now}, s.o.MaxCached)
	s.mu.Unlock()
	return out, nil
}

func (s *Service) collect(ctx context.Context, pkg string, user int, dbs []deviceapi.AppDatabase) ([]dbView, []string) {
	var hidden []string
	var app []deviceapi.AppDatabase
	for _, d := range dbs {
		if libraryDB(d.Path) {
			hidden = append(hidden, path.Base(d.Path))
		} else {
			app = append(app, d)
		}
	}
	slices.SortStableFunc(app, func(a, b deviceapi.AppDatabase) int {
		return cmp.Or(cmp.Compare(b.Size, a.Size), strings.Compare(a.Path, b.Path))
	})
	var views []dbView
	for i, d := range app {
		if i >= summaryDBs {
			break
		}
		v := dbView{db: d}
		sc, err := s.schema(ctx, pkg, user, d)
		if err != nil {
			v.unreadable = true
			views = append(views, v)
			continue
		}
		v.room = slices.ContainsFunc(sc.tables, func(t table) bool { return t.name == "room_master_table" })
		shown, hid := visible(sc)
		v.hidden = hid
		cs := s.counts(ctx, pkg, user, d, shown)
		for _, t := range shown {
			v.tables = append(v.tables, tableView{t: t, count: cs[t.name]})
		}
		slices.SortStableFunc(v.tables, func(a, b tableView) int {
			if a.count.known != b.count.known {
				if a.count.known {
					return -1
				}
				return 1
			}
			return cmp.Or(cmp.Compare(b.count.n, a.count.n), strings.Compare(a.t.name, b.t.name))
		})
		for j := range v.tables {
			if j >= summaryTables {
				break
			}
			v.tables[j].hints = s.sample(ctx, pkg, user, d.Path, v.tables[j].t)
		}
		views = append(views, v)
	}
	if len(app) > summaryDBs {
		for _, d := range app[summaryDBs:] {
			hidden = append(hidden, path.Base(d.Path))
		}
	}
	return views, hidden
}

func render(pkg string, total int, views []dbView, hidden []string) string {
	for _, lim := range [][2]int{{8, 6}, {6, 5}, {5, 4}, {4, 3}, {3, 3}, {2, 2}, {1, 2}, {0, 0}} {
		out := renderWith(pkg, total, views, hidden, lim[0], lim[1])
		if len(out) <= MaxSummary {
			return out
		}
	}
	out := renderWith(pkg, total, views, hidden, 0, 0)
	if i := strings.LastIndexByte(out[:MaxSummary-4], '\n'); i > 0 {
		return out[:i] + "\n…"
	}
	return cutRunes(out, MaxSummary/4)
}

func renderWith(pkg string, total int, views []dbView, hidden []string, maxTables, maxCols int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s — %d SQLite (live)\n", pkg, total)
	var hid []string
	hid = append(hid, hidden...)
	for _, v := range views {
		b.WriteString(v.db.Path + " " + human(v.db.Size))
		if v.db.WAL {
			b.WriteString(" wal")
		}
		if v.room {
			b.WriteString(" (Room)")
		}
		if v.unreadable {
			b.WriteString(" unreadable\n")
			continue
		}
		b.WriteByte('\n')
		for i, t := range v.tables {
			if i >= maxTables {
				fmt.Fprintf(&b, "  …+%d tables\n", len(v.tables)-i)
				break
			}
			fmt.Fprintf(&b, "  %s (%s)  %s\n", t.t.name, t.count, columns(t, maxCols))
		}
		hid = append(hid, v.hidden...)
	}
	if len(hid) > 0 {
		b.WriteString("hidden: " + strings.Join(hid, ", ") + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func columns(t tableView, maxCols int) string {
	var parts []string
	for i, c := range t.t.cols {
		if i >= maxCols {
			parts = append(parts, fmt.Sprintf("…+%d", len(t.t.cols)-i))
			break
		}
		p := c.name
		if c.typ != "" {
			p += " " + c.typ
		}
		if c.pk {
			p += " PK"
		}
		if ref, ok := t.t.fks[c.name]; ok {
			p += "→" + ref
		}
		if h := t.hints[c.name]; h != "" {
			p += " " + h
		}
		if Sensitive(c.name) {
			p += " ⚠"
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, " · ")
}
