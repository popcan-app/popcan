package applive

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

var (
	ErrInvalid    = errors.New("applive: invalid query or arguments")
	ErrStatement  = errors.New("applive: only one select, with or values statement is allowed")
	ErrCredential = errors.New("applive: credential columns are masked; name other columns, and use * only in the outer select")
	ErrNotFound   = errors.New("applive: no such database")
	ErrRefused    = errors.New("applive: the device refused the statement")
	ErrTimeout    = errors.New("applive: the query ran out of time")
	ErrSchema     = errors.New("applive: the database schema is too large to check for credential columns")
)

const (
	QueryTimeoutMs = 1000
	DefaultLimit   = 50
	MaxLimit       = 200
	schemaRows     = deviceapi.MaxQueryRows
	Masked         = "[masked]"
)

type Querier interface {
	Databases(ctx context.Context, pkg string, user int) ([]deviceapi.AppDatabase, error)
	Query(ctx context.Context, q deviceapi.AppQuery) (deviceapi.AppQueryResult, error)
}

type Options struct {
	Now       func() time.Time
	CacheFor  time.Duration
	MaxCached int
	MaxMarks  int
}

type Service struct {
	q Querier
	o Options

	mu      sync.Mutex
	schemas map[string]cached[schema]
	sums    map[string]cached[string]
	marks   map[string]mark
	nextMk  int
}

type cached[T any] struct {
	v  T
	at time.Time
}

func New(q Querier, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.CacheFor <= 0 {
		o.CacheFor = time.Hour
	}
	if o.MaxCached <= 0 {
		o.MaxCached = 64
	}
	if o.MaxMarks <= 0 {
		o.MaxMarks = 256
	}
	return &Service{q: q, o: o, schemas: map[string]cached[schema]{}, sums: map[string]cached[string]{}, marks: map[string]mark{}}
}

type (
	Rows        = agenttools.AppRows
	Hit         = agenttools.AppHit
	TableChange = agenttools.AppTableChange
	NewRows     = agenttools.AppNewRows
	Diff        = agenttools.AppDiff
)

var credSubstrings = []string{"token", "secret", "password", "passwd", "cookie", "session", "credential", "apikey", "api_key", "authoriz", "privatekey", "private_key", "passphrase", "passcode"}

var credWords = map[string]bool{"auth": true, "oauth": true, "otp": true, "pwd": true, "pin": true, "pass": true, "sid": true, "jwt": true, "bearer": true, "csrf": true, "xsrf": true}

// Sensitive reports whether a column name looks like it holds credentials.
func Sensitive(name string) bool {
	l := lower(name)
	for _, s := range credSubstrings {
		if strings.Contains(l, s) {
			return true
		}
	}
	var word []rune
	prev := rune(0)
	flush := func() bool {
		hit := credWords[lower(string(word))]
		word = word[:0]
		return hit
	}
	for _, r := range name {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			if flush() {
				return true
			}
		case unicode.IsUpper(r) && unicode.IsLower(prev):
			if flush() {
				return true
			}
			word = append(word, r)
		default:
			word = append(word, r)
		}
		prev = r
	}
	return flush()
}

func mapDeviceErr(err error) error {
	switch deviceapi.Code(err) {
	case "not_found":
		return ErrNotFound
	case "rejected":
		return ErrRefused
	case "timeout":
		return ErrTimeout
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrTimeout
	}
	return err
}

func (s *Service) run(ctx context.Context, pkg string, user int, db, sql string, limit int) (deviceapi.AppQueryResult, error) {
	ctx, cancel := context.WithTimeout(ctx, QueryTimeoutMs*time.Millisecond+2*time.Second)
	defer cancel()
	res, err := s.q.Query(ctx, deviceapi.AppQuery{Package: pkg, User: user, DB: db, SQL: sql, MaxRows: limit, TimeoutMs: QueryTimeoutMs})
	if err != nil {
		return res, mapDeviceErr(err)
	}
	return res, nil
}

func (s *Service) databases(ctx context.Context, pkg string, user int) ([]deviceapi.AppDatabase, error) {
	dbs, err := s.q.Databases(ctx, pkg, user)
	if err != nil {
		return nil, mapDeviceErr(err)
	}
	return dbs, nil
}

// resolve finds db among the app's databases: a full path, or a file name that is unique.
func resolve(dbs []deviceapi.AppDatabase, db string) (deviceapi.AppDatabase, error) {
	var hit []deviceapi.AppDatabase
	for _, d := range dbs {
		if d.Path == db {
			return d, nil
		}
		if !strings.Contains(db, "/") && path.Base(d.Path) == db {
			hit = append(hit, d)
		}
	}
	if len(hit) != 1 {
		return deviceapi.AppDatabase{}, ErrNotFound
	}
	return hit[0], nil
}

// Query runs one read statement on the live database. With mask, credential columns
// are refused in the statement and masked in the answer.
func (s *Service) Query(ctx context.Context, pkg string, user int, db, sql string, args []any, limit int, mask bool) (Rows, error) {
	if !deviceapi.ValidPackage(pkg) || !deviceapi.ValidProfileUser(user) {
		return Rows{}, ErrInvalid
	}
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)
	toks, err := tokenize(sql)
	if err != nil {
		return Rows{}, err
	}
	if err := checkSQL(toks, nil); err != nil {
		return Rows{}, err
	}
	bound, err := bind(sql, toks, args)
	if err != nil {
		return Rows{}, err
	}
	dbs, err := s.databases(ctx, pkg, user)
	if err != nil {
		return Rows{}, err
	}
	d, err := resolve(dbs, db)
	if err != nil {
		return Rows{}, err
	}
	if mask {
		sc, err := s.schema(ctx, pkg, user, d)
		if err != nil {
			return Rows{}, err
		}
		if sc.partial {
			return Rows{}, ErrSchema
		}
		if err := checkSQL(toks, sc.isSensitive); err != nil {
			return Rows{}, err
		}
	}
	res, err := s.run(ctx, pkg, user, d.Path, bound, limit)
	if err != nil {
		return Rows{}, err
	}
	out := Rows{DB: d.Path, Columns: res.Columns, Rows: res.Rows, Truncated: res.Truncated, PossiblyIncomplete: res.Immutable}
	if mask {
		out.Masked = maskRows(out.Columns, out.Rows)
	}
	return out, nil
}

func maskRows(cols []string, rows [][]any) []string {
	var masked []string
	for i, c := range cols {
		if !Sensitive(c) {
			continue
		}
		masked = append(masked, c)
		for _, r := range rows {
			if i < len(r) && r[i] != nil {
				r[i] = Masked
			}
		}
	}
	return masked
}

// Compact cuts every string cell to maxCell runes and drops rows from the end until the
// JSON form fits maxBytes.
func Compact(r Rows, maxCell, maxBytes int) Rows {
	out := r
	out.Rows = make([][]any, len(r.Rows))
	for i, row := range r.Rows {
		nr := make([]any, len(row))
		for j, v := range row {
			if s, ok := v.(string); ok {
				v = cutRunes(s, maxCell)
			}
			nr[j] = v
		}
		out.Rows[i] = nr
	}
	for len(out.Rows) > 0 {
		b, err := json.Marshal(out)
		if err == nil && len(b) <= maxBytes {
			break
		}
		out.Rows = out.Rows[:len(out.Rows)*3/4]
		out.Truncated = true
	}
	return out
}

func cutRunes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := 0
	for j := range s {
		if i == n {
			return s[:j] + "…"
		}
		i++
	}
	return s
}

type table struct {
	name    string
	view    bool
	virtual bool
	noRowid bool
	cols    []column
	fks     map[string]string
	ddl     string
}

type column struct {
	name, typ string
	pk        bool
}

type schema struct {
	tables    []table
	sensitive map[string]bool
	names     map[string]bool
	partial   bool
}

// isSensitive: a credential column or view of the schema, or a name that looks like a
// credential and is no table of the schema, such as a column added since it was read.
func (sc schema) isSensitive(name string) bool {
	l := lower(name)
	return sc.sensitive[l] || Sensitive(name) && !sc.names[l]
}

func (s *Service) schema(ctx context.Context, pkg string, user int, d deviceapi.AppDatabase) (schema, error) {
	key := strings.Join([]string{pkg, itoa(int64(user)), d.Path, itoa(d.Size), itoa(d.Mtime)}, "\x00")
	now := s.o.Now()
	s.mu.Lock()
	if c, ok := s.schemas[key]; ok && now.Sub(c.at) < s.o.CacheFor {
		s.mu.Unlock()
		return c.v, nil
	}
	s.mu.Unlock()
	sc, err := s.loadSchema(ctx, pkg, user, d.Path)
	if err != nil {
		return schema{}, err
	}
	s.mu.Lock()
	putCapped(s.schemas, key, cached[schema]{sc, now}, s.o.MaxCached)
	s.mu.Unlock()
	return sc, nil
}

// Known names the databases of an app that were read within CacheFor, without those of libraries. It asks the phone nothing.
func (s *Service) Known(pkg string) []string {
	now := s.o.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for k, c := range s.schemas {
		if p := strings.Split(k, "\x00"); p[0] == pkg && now.Sub(c.at) < s.o.CacheFor && !libraryDB(p[2]) {
			out = append(out, path.Base(p[2]))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func putCapped[T any](m map[string]cached[T], key string, v cached[T], limit int) {
	if _, ok := m[key]; !ok && len(m) >= limit {
		oldest := ""
		for k, c := range m {
			if oldest == "" || c.at.Before(m[oldest].at) || c.at.Equal(m[oldest].at) && k < oldest {
				oldest = k
			}
		}
		delete(m, oldest)
	}
	m[key] = v
}

const (
	masterSQL  = `select type, name, sql from sqlite_master where type in ('table','view') and name not like 'sqlite\_%' escape '\' order by name`
	columnsSQL = `select m.name, p.name, p.type, p.pk from sqlite_master m join pragma_table_info(m.name) p where m.type in ('table','view') and m.name not like 'sqlite\_%' escape '\' order by m.name, p.cid`
	fkSQL      = `select m.name, f."from", f."table", f."to" from sqlite_master m join pragma_foreign_key_list(m.name) f where m.type = 'table'`
)

func (s *Service) loadSchema(ctx context.Context, pkg string, user int, db string) (schema, error) {
	master, err := s.run(ctx, pkg, user, db, masterSQL, schemaRows)
	if err != nil {
		return schema{}, err
	}
	cols, err := s.run(ctx, pkg, user, db, columnsSQL, schemaRows)
	if err != nil {
		return schema{}, err
	}
	sc := schema{sensitive: map[string]bool{}, names: map[string]bool{}, partial: master.Truncated || cols.Truncated}
	idx := map[string]int{}
	for _, r := range master.Rows {
		if len(r) < 3 {
			continue
		}
		name, ddl := str(r[1]), str(r[2])
		up := strings.ToUpper(ddl)
		sc.tables = append(sc.tables, table{
			name: name, view: str(r[0]) == "view", ddl: ddl, fks: map[string]string{},
			virtual: strings.HasPrefix(strings.TrimSpace(up), "CREATE VIRTUAL"), noRowid: strings.Contains(up, "WITHOUT ROWID"),
		})
		idx[name] = len(sc.tables) - 1
		sc.names[lower(name)] = true
	}
	for _, r := range cols.Rows {
		if len(r) < 4 {
			continue
		}
		i, ok := idx[str(r[0])]
		c := str(r[1])
		if !ok || c == "" {
			continue
		}
		sc.tables[i].cols = append(sc.tables[i].cols, column{name: c, typ: str(r[2]), pk: num(r[3]) > 0})
		if Sensitive(c) {
			sc.sensitive[lower(c)] = true
		}
	}
	if fk, err := s.run(ctx, pkg, user, db, fkSQL, schemaRows); err == nil {
		for _, r := range fk.Rows {
			if len(r) >= 4 {
				if i, ok := idx[str(r[0])]; ok {
					sc.tables[i].fks[str(r[1])] = str(r[2]) + "." + str(r[3])
				}
			}
		}
	}
	for _, t := range sc.tables {
		if t.view && viewSensitive(t.ddl, sc.isSensitive) {
			sc.sensitive[lower(t.name)] = true
		}
	}
	return sc, nil
}

// viewSensitive: a view can rename columns, so one that mentions a credential column or
// takes a wildcard counts as a credential name itself.
func viewSensitive(ddl string, sensitive func(string) bool) bool {
	toks, err := tokenize(ddl)
	if err != nil {
		return true
	}
	for i, t := range toks {
		if (t.kind == tIdent || t.kind == tString) && sensitive(t.text) {
			return true
		}
		if t.kind == tPunct && t.text == "*" && i > 0 {
			p := toks[i-1]
			if keyword(p, "select", "distinct", "all") || p.kind == tPunct && (p.text == "," || p.text == ".") {
				return true
			}
		}
	}
	return false
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	}
	return ""
}

func num(v any) int64 {
	switch x := v.(type) {
	case json.Number:
		n, err := x.Int64()
		if err != nil {
			f, _ := x.Float64()
			return int64(f)
		}
		return n
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	case bool:
		if x {
			return 1
		}
	}
	return 0
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
