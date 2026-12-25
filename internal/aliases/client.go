package aliases

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/msgscan"
)

const (
	wait       = 20 * time.Second
	maxAnswer  = 1 << 20
	maxDomains = 100
	maxPages   = 5
	noteStart  = "Made by Popcan for "
)

// What a service said, in this package's words; its own text goes nowhere.
var (
	ErrKey         = errors.New("key")
	ErrRefused     = errors.New("refused")
	ErrLimit       = errors.New("limit")
	ErrDomain      = errors.New("domain")
	ErrUnreachable = errors.New("unreachable")
	ErrService     = errors.New("service")
)

var (
	keyText  = regexp.MustCompile(`^[\x21-\x7e]{10,512}$`)
	hostText = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
	prefix   = regexp.MustCompile(`[^a-z0-9]+`)
)

// Domain is one the owner's account can make aliases on.
type Domain struct {
	Name string `json:"name"`
	Own  bool   `json:"own" doc:"A domain or a subdomain of the owner's, not one everybody at the service shares"`
}

// client is an alias service with the key of the owner's account.
type client interface {
	domains(ctx context.Context) ([]Domain, error)
	// find is an address that is on and belongs to the site, or nothing. host is where on the site it is needed.
	find(ctx context.Context, host, site string) (string, error)
	on(ctx context.Context, address string) (bool, error)
	// create makes an address on the domain, or on the account's own choice when it is empty.
	create(ctx context.Context, host, site, domain string) (string, error)
}

func newHTTP() *http.Client {
	d := &net.Dialer{Timeout: wait, Control: dialguard.Public.Control(ErrUnreachable)}
	return &http.Client{
		Timeout: wait, Transport: &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: wait, ForceAttemptHTTP2: true, IdleConnTimeout: time.Minute},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type caller struct {
	base   string
	hc     *http.Client
	header http.Header
}

func (c caller) do(ctx context.Context, method, path string, q url.Values, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return ErrService
		}
		body = bytes.NewReader(b)
	}
	at := c.base + path
	if len(q) > 0 {
		at += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, at, body)
	if err != nil {
		return ErrService
	}
	req.Header = c.header.Clone()
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.hc.Do(req)
	if err != nil {
		return ErrUnreachable
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer+1))
	switch {
	case err != nil:
		return ErrUnreachable
	case res.StatusCode == http.StatusUnauthorized:
		return ErrKey
	case res.StatusCode == http.StatusTooManyRequests:
		return ErrLimit
	case res.StatusCode >= 500:
		return ErrUnreachable
	case res.StatusCode >= 400:
		return ErrRefused
	case res.StatusCode >= 300 || len(b) > maxAnswer || json.Unmarshal(b, out) != nil:
		return ErrService
	}
	return nil
}

func address(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || len(s) > 320 || !hostText.MatchString(s[strings.LastIndexByte(s, '@')+1:]) {
		return "", false
	}
	return s, true
}

func made(s string) (string, error) {
	a, ok := address(s)
	if !ok {
		return "", ErrService
	}
	return a, nil
}

// names says whether the text names a host of the site.
func names(text, site string) bool {
	for word := range strings.FieldsFuncSeq(strings.ToLower(text), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '.' && r != '-' && r != '@'
	}) {
		if word = strings.Trim(word, ".-"); hostText.MatchString(word) && msgscan.Site(word) == site {
			return true
		}
	}
	return false
}

// label is the site's name without its public suffix.
func label(site string) string {
	name := site
	if suffix, _ := publicsuffix.PublicSuffix(site); suffix != site {
		name = strings.TrimSuffix(site, "."+suffix)
	}
	name = strings.Trim(prefix.ReplaceAllString(name, "-"), "-")
	if name = strings.Trim(name[:min(len(name), 20)], "-"); name == "" {
		return "site"
	}
	return name
}
