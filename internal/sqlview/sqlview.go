package sqlview

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

var (
	ErrInvalid  = errors.New("sqlview: invalid request")
	ErrDenied   = errors.New("sqlview: statement not allowed")
	ErrTooLarge = errors.New("sqlview: limit exceeded")
	ErrNotFound = errors.New("sqlview: not found")
	ErrFailed   = errors.New("sqlview: statement failed")
)

const (
	MaxRows        = 1000
	MaxCellBytes   = 64 << 10
	MaxResultBytes = 4 << 20
	MaxSQLBytes    = 100_000
	MaxArgs        = 100
	MaxTables      = 200
	StmtTimeout    = 5 * time.Second
)

type Mode int32

const (
	ModeRead Mode = iota
	ModeWrite
	ModeData
	ModeCopy
)

func Authorizer(mode func() Mode) sqlite.AuthorizerFn {
	return func(action sqlite.AuthorizerActionCode, arg1, arg2, _, _ string) sqlite.AuthorizerReturnCode {
		m := mode()
		if m == ModeCopy {
			return sqlite.AuthorizerOK
		}
		// The raw pages of the file, which hold what was deleted.
		if strings.EqualFold(arg1, "sqlite_dbpage") || strings.EqualFold(arg1, "dbstat") {
			return sqlite.AuthorizerDeny
		}
		switch action {
		case sqlite.AuthSelect, sqlite.AuthRead, sqlite.AuthRecursive:
			return sqlite.AuthorizerOK
		case sqlite.AuthFunction:
			if strings.EqualFold(arg1, "load_extension") || strings.HasPrefix(strings.ToLower(arg1), "fts3_tokenizer") {
				return sqlite.AuthorizerDeny
			}
			return sqlite.AuthorizerOK
		case sqlite.AuthPragma:
			switch strings.ToLower(arg1) {
			case "table_info", "table_xinfo", "index_list", "index_info", "table_list", "foreign_key_list", "data_version":
				return sqlite.AuthorizerOK
			}
			return sqlite.AuthorizerDeny
		case sqlite.AuthInsert, sqlite.AuthUpdate, sqlite.AuthDelete:
			if m == ModeRead {
				return sqlite.AuthorizerDeny
			}
			return sqlite.AuthorizerOK
		case sqlite.AuthCreateTable, sqlite.AuthCreateIndex, sqlite.AuthDropTable, sqlite.AuthDropIndex,
			sqlite.AuthAlterTable, sqlite.AuthCreateView, sqlite.AuthDropView, sqlite.AuthCreateTrigger, sqlite.AuthDropTrigger,
			sqlite.AuthReindex, sqlite.AuthAnalyze:
			if m == ModeWrite {
				return sqlite.AuthorizerOK
			}
			return sqlite.AuthorizerDeny
		case sqlite.AuthCreateVTable, sqlite.AuthDropVTable:
			if m == ModeWrite && strings.EqualFold(arg2, searchModule) {
				return sqlite.AuthorizerOK
			}
			return sqlite.AuthorizerDeny
		}
		return sqlite.AuthorizerDeny
	}
}

// searchModule is the one virtual table module a statement may use.
const searchModule = "fts5"

func Configure(sc *sql.Conn, mode func() Mode) error {
	_, _ = sqlite.Limit(sc, 7, 0)
	_, _ = sqlite.Limit(sc, 0, MaxCellBytes*16)
	_, _ = sqlite.Limit(sc, 1, MaxSQLBytes)
	return sc.Raw(func(dc any) error {
		r, ok := dc.(sqlite.AuthorizerRegisterer)
		if !ok {
			return ErrFailed
		}
		return r.RegisterAuthorizer(Authorizer(mode))
	})
}

func CheckSQL(q string, args []any) error {
	switch {
	case q == "":
		return fmt.Errorf("%w: the SQL statement is empty", ErrInvalid)
	case len(q) > MaxSQLBytes:
		return fmt.Errorf("%w: the SQL statement is %d bytes, at most %d", ErrInvalid, len(q), MaxSQLBytes)
	case !utf8.ValidString(q):
		return fmt.Errorf("%w: the SQL statement is not valid UTF-8", ErrInvalid)
	case len(args) > MaxArgs:
		return fmt.Errorf("%w: %d parameters, at most %d", ErrInvalid, len(args), MaxArgs)
	}
	if strings.Contains(strings.ToUpper(q), "VACUUM") {
		return fmt.Errorf("%w: VACUUM", ErrDenied)
	}
	for i, a := range args {
		switch v := a.(type) {
		case nil, bool, int, int64, float64:
		case string:
			if len(v) > MaxCellBytes*16 {
				return fmt.Errorf("%w: parameter %d is %d bytes, at most %d", ErrTooLarge, i+1, len(v), MaxCellBytes*16)
			}
		default:
			return fmt.Errorf("%w: parameter %d is a %s; use null, a boolean, a number or a string", ErrInvalid, i+1, argKind(a))
		}
	}
	return nil
}

func NormArgs(args []any) []any {
	out := make([]any, len(args))
	for i, a := range args {
		if b, ok := a.(bool); ok {
			if b {
				out[i] = int64(1)
			} else {
				out[i] = int64(0)
			}
			continue
		}
		out[i] = a
	}
	return out
}

const refusedFunction = "SQL logic error: not authorized"

func MapErr(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: time limit", ErrTooLarge)
	}
	if e, ok := errors.AsType[*sqlite.Error](err); ok {
		switch e.Code() & 0xff {
		case sqlite3.SQLITE_AUTH:
			return ErrDenied
		case sqlite3.SQLITE_FULL, sqlite3.SQLITE_TOOBIG:
			return ErrTooLarge
		case sqlite3.SQLITE_INTERRUPT:
			return fmt.Errorf("%w: time limit", ErrTooLarge)
		case sqlite3.SQLITE_ERROR:
			// SQLite has no code of its own for a function the authorizer refused.
			if strings.HasPrefix(e.Error(), refusedFunction) {
				return ErrDenied
			}
		}
	}
	return fmt.Errorf("%w: %s", ErrFailed, sqliteMessage(err.Error()))
}

func sqliteMessage(msg string) string {
	if i := strings.LastIndex(msg, " ("); i > 0 && strings.HasSuffix(msg, ")") {
		msg = msg[:i]
	}
	msg = strings.Map(func(r rune) rune {
		if r < 0x20 || r == utf8.RuneError {
			return ' '
		}
		return r
	}, msg)
	if len(msg) > 300 {
		msg = msg[:300]
		for !utf8.ValidString(msg) {
			msg = msg[:len(msg)-1]
		}
	}
	return msg
}

func argKind(a any) string {
	switch a.(type) {
	case []any:
		return "list"
	case map[string]any:
		return "object"
	}
	return fmt.Sprintf("%T", a)
}

type Result struct {
	Columns   []string `json:"columns"`
	Rows      [][]any  `json:"rows"`
	Truncated bool     `json:"truncated"`
}

type Blob struct {
	Blob int    `json:"$blob"`
	Mime string `json:"$mime,omitempty"`
	Head []byte `json:"$head,omitempty"`
}

type Options struct {
	BlobHead int
}

func Query(ctx context.Context, c *sql.Conn, q string, args []any, o Options) (res Result, err error) {
	defer func() {
		if recover() != nil {
			res, err = Result{}, ErrFailed
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, StmtTimeout)
	defer cancel()
	rows, err := c.QueryContext(ctx, q, NormArgs(args)...)
	if err != nil {
		return Result{}, MapErr(err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	res = Result{Columns: cols, Rows: [][]any{}}
	total := 0
	for rows.Next() {
		if len(res.Rows) >= MaxRows || total > MaxResultBytes {
			res.Truncated = true
			break
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return Result{}, ErrFailed
		}
		for i, v := range vals {
			vals[i], total = cell(v, total, o)
		}
		res.Rows = append(res.Rows, vals)
	}
	if err := rows.Err(); err != nil {
		return Result{}, MapErr(err)
	}
	return res, nil
}

func cell(v any, total int, o Options) (any, int) {
	switch x := v.(type) {
	case []byte:
		b := Blob{Blob: len(x)}
		if o.BlobHead > 0 && len(x) > 0 {
			b.Head = append([]byte(nil), x[:min(len(x), o.BlobHead)]...)
			if m := http.DetectContentType(x[:min(len(x), 512)]); m != "application/octet-stream" && !strings.HasPrefix(m, "text/") {
				b.Mime = m
			}
		}
		return b, total + 16 + len(b.Head)*2
	case string:
		if len(x) > MaxCellBytes {
			x = strings.ToValidUTF8(x[:MaxCellBytes], "")
		}
		return x, total + len(x)
	case time.Time:
		return x.Unix(), total + 8
	}
	return v, total + 8
}
