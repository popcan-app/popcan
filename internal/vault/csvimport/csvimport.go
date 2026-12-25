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
	maxURL    = 4000

	// AppScheme is how password managers write an Android app into the url column.
	AppScheme = "androidapp://"
)

type Login struct {
	Name     string
	URL      string
	Username string
	Password string
	Email    string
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
	"email address": "email",
	"totp":          "totp", "login_totp": "totp", "otpauth": "totp", "otp": "totp", "one-time password": "totp",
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
			URL:      textcap.Line(get(rec, "url"), maxURL),
			Username: textcap.Line(get(rec, "username"), 300),
			Password: strings.TrimRight(get(rec, "password"), "\r\n"),
			Email:    textcap.Line(get(rec, "email"), 300),
			Note:     textcap.Clean(get(rec, "note"), 2000),
			TOTP:     textcap.Line(get(rec, "totp"), 500),
		}
		if l.Password == "" && l.TOTP == "" || strings.ContainsRune(l.Password, 0) {
			res.Skipped++
			continue
		}
		if l.Name == "" {
			l.Name = firstOf(Places(l.URL))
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

// Places are the sites and apps of a url column, which may hold several, comma-separated. After the first one each needs
// its scheme, and nothing after a query counts: a comma inside an address must not bind the login to another site.
func Places(urls string) (sites, apps []string) {
	first := true
	for u := range strings.SplitSeq(urls, ",") {
		u = strings.TrimSpace(u)
		if !first && !strings.Contains(u, "://") {
			continue
		}
		first = false
		if app, ok := strings.CutPrefix(u, AppScheme); ok {
			apps = append(apps, strings.TrimSuffix(app, "/"))
		} else if h := hostOf(u); h != "" {
			sites = append(sites, h)
		}
		if strings.ContainsAny(u, "?#") {
			break
		}
	}
	return sites, apps
}

func firstOf(sites, apps []string) string {
	for _, l := range [][]string{sites, apps} {
		if len(l) > 0 {
			return l[0]
		}
	}
	return ""
}
