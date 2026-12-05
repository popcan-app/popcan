package csvimport

import (
	"encoding/csv"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrTooLarge = errors.New("csvimport: file too large")
	ErrFormat   = errors.New("csvimport: unknown format")
)

const (
	MaxBytes  = 1 << 20
	MaxRows   = 5000
	MaxField  = 4096
	maxFields = 64
)

type Login struct {
	Name     string
	URL      string
	Username string
	Password string
	Note     string
	TOTP     string
}

type Result struct {
	Logins  []Login
	Skipped int
}

var aliases = map[string]string{
	"name": "name", "title": "name", "account": "name",
	"url": "url", "login_uri": "url", "website": "url", "uri": "url", "web site": "url",
	"username": "username", "login_username": "username", "user": "username", "email": "username", "login": "username",
	"password": "password", "login_password": "password", "pass": "password",
	"note": "note", "notes": "note", "extra": "note", "comment": "note",
	"totp": "totp", "login_totp": "totp", "otpauth": "totp", "otp": "totp", "one-time password": "totp",
}

func Parse(data []byte) (Result, error) {
	if len(data) > MaxBytes {
		return Result{}, ErrTooLarge
	}
	s := strings.TrimPrefix(strings.ToValidUTF8(string(data), "\uFFFD"), "\uFEFF")
	r := csv.NewReader(strings.NewReader(s))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.ReuseRecord = true
	header, err := r.Read()
	if err != nil {
		return Result{}, ErrFormat
	}
	if len(header) > maxFields {
		return Result{}, ErrFormat
	}
	cols := map[string]int{}
	for i, h := range header {
		if f, ok := aliases[strings.ToLower(strings.TrimSpace(h))]; ok {
			if _, dup := cols[f]; !dup {
				cols[f] = i
			}
		}
	}
	if _, ok := cols["password"]; !ok {
		return Result{}, ErrFormat
	}
	get := func(rec []string, f string) string {
		i, ok := cols[f]
		if !ok || i >= len(rec) {
			return ""
		}
		v := rec[i]
		if len(v) > MaxField {
			v = v[:MaxField]
			for !utf8.ValidString(v) {
				v = v[:len(v)-1]
			}
		}
		return v
	}
	var res Result
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			res.Skipped++
			if res.Skipped > MaxRows {
				return Result{}, ErrFormat
			}
			continue
		}
		if len(res.Logins) == MaxRows {
			res.Skipped++
			continue
		}
		l := Login{
			Name:     textcap.Line(get(rec, "name"), 200),
			URL:      textcap.Line(get(rec, "url"), 500),
			Username: textcap.Line(get(rec, "username"), 300),
			Password: strings.TrimRight(get(rec, "password"), "\r\n"),
			Note:     textcap.Clean(get(rec, "note"), 2000),
			TOTP:     textcap.Line(get(rec, "totp"), 500),
		}
		if l.Password == "" || strings.ContainsRune(l.Password, 0) {
			res.Skipped++
			continue
		}
		if l.Name == "" {
			l.Name = hostOf(l.URL)
		}
		if l.Name == "" {
			l.Name = l.Username
		}
		if l.Name == "" {
			res.Skipped++
			continue
		}
		res.Logins = append(res.Logins, l)
	}
	return res, nil
}

func hostOf(u string) string {
	u = strings.TrimSpace(u)
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	}
	if i := strings.IndexAny(u, "/?#"); i >= 0 {
		u = u[:i]
	}
	if i := strings.LastIndex(u, "@"); i >= 0 {
		u = u[i+1:]
	}
	return textcap.Line(u, 200)
}

func Host(u string) string { return hostOf(u) }
