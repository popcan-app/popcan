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
	return func(action sqlite.AuthorizerActionCode, arg1, _, _, _ string) sqlite.AuthorizerReturnCode {
		m := mode()
		if m == ModeCopy {
			return sqlite.AuthorizerOK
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
			case "table_info", "table_xinfo", "index_list", "index_info", "table_list", "foreign_key_list":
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
		}
		return sqlite.AuthorizerDeny
	}
}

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
	if q == "" || len(q) > MaxSQLBytes || !utf8.ValidString(q) || len(args) > MaxArgs {
		return ErrInvalid
	}
	if strings.Contains(strings.ToUpper(q), "VACUUM") {
		return ErrDenied
	}
	for _, a := range args {
		switch v := a.(type) {
		case nil, bool, int, int64, float64:
		case string:
			if len(v) > MaxCellBytes*16 {
				return ErrTooLarge
			}
		default:
			return ErrInvalid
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

func MapErr(err error) error {
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "not authorized"):
		return ErrDenied
	case strings.Contains(msg, "full") || strings.Contains(msg, "too big"):
		return ErrTooLarge
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "interrupt"):
		return fmt.Errorf("%w: time limit", ErrTooLarge)
	}
	return ErrFailed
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
