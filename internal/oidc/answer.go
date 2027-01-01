package oidc

import (
	"context"
	"errors"
	"net"
	"net/url"
	"slices"
	"strings"
)

const (
	maxWord   = 2048
	challenge = 43
)

// Refused is an error of Answer that knows the app's own form, where whoever has a password still gets in.
type Refused struct {
	Err  error
	Form string
}

func (r *Refused) Error() string { return r.Err.Error() }
func (r *Refused) Unwrap() error { return r.Err }

// question is what is left of one that was read whole.
type question struct{ back, state, nonce, challenge string }

func (p *Provider) Answer(ctx context.Context, app string, w Who, q Asked) (string, error) {
	if q.From == Browser && w.Session == "" {
		return "", ErrClosed
	}
	turn := p.grants.turn(app)
	place, err := p.o.Apps.SignInOf(ctx, app)
	if err != nil {
		return "", err
	}
	if !place.On && q.From != Arrangement {
		return "", &Refused{ErrOff, place.Form}
	}
	asked, err := read(app, q.Query)
	if err != nil {
		return "", err
	}
	to, ok := wayBack(asked.back, []string{q.At, place.Address}, place.Back)
	if !ok {
		return "", ErrBack
	}
	if err := p.o.People.May(ctx, app, w); err != nil {
		return "", err
	}
	if _, err := p.keys(ctx); err != nil {
		return "", err
	}
	claims, err := p.o.People.Claims(ctx, app, w, q.From == Arrangement)
	if err != nil {
		return "", err
	}
	if claims.Sub == "" {
		return "", errKey
	}
	code, err := p.grants.put(grant{
		app: app, who: w, claims: claims, back: asked.back, challenge: asked.challenge, nonce: asked.nonce, from: q.From, at: p.o.Now(),
	}, turn)
	if err != nil {
		return "", &Refused{err, place.Form}
	}
	more := url.Values{"code": {code}}
	if asked.state != "" {
		more.Set("state", asked.state)
	}
	sign := "?"
	if strings.Contains(to, "?") {
		sign = "&"
	}
	return to + sign + more.Encode(), nil
}

// one is the value of a word that may stand there once.
func one(v url.Values, name string) (string, bool) {
	all := v[name]
	if len(all) == 0 {
		return "", true
	}
	return all[0], len(all) == 1 && len(all[0]) <= maxWord
}

func read(app string, v url.Values) (question, error) {
	words := map[string]string{}
	for _, name := range []string{
		"response_type", "response_mode", "client_id", "redirect_uri", "scope", "state", "nonce", "code_challenge", "code_challenge_method", "request", "request_uri",
	} {
		word, ok := one(v, name)
		if !ok {
			return question{}, ErrAsk
		}
		words[name] = word
	}
	mode, method, sum := words["response_mode"], words["code_challenge_method"], words["code_challenge"]
	switch {
	case words["response_type"] != "code", words["client_id"] != app, mode != "" && mode != "query", words["request"] != "", words["request_uri"] != "",
		!slices.Contains(strings.Fields(words["scope"]), "openid"),
		(sum != "" || method != "") && (method != "S256" || len(sum) != challenge):
		return question{}, ErrAsk
	}
	return question{back: words["redirect_uri"], state: words["state"], nonce: words["nonce"], challenge: sum}, nil
}

// wayBack puts the address together from what is known, so that no other reading of the one asked for can lead elsewhere.
func wayBack(asked string, at, back []string) (string, bool) {
	from, path, ok := originOf(asked)
	if !ok || !slices.Contains(back, path) {
		return "", false
	}
	for _, known := range at {
		if o, rest, ok := originOf(known); ok && rest == "" && o == from {
			return o + path, true
		}
	}
	return "", false
}

// originOf cuts an address into scheme, host and port, and all behind them.
func originOf(address string) (origin, rest string, ok bool) {
	if strings.ContainsFunc(address, func(c rune) bool { return c <= ' ' || c >= 0x7f || c == '\\' || c == '#' || c == '@' }) {
		return "", "", false
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || u.Opaque != "" {
		return "", "", false
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	_, rest, _ = strings.Cut(address, "://")
	if i := strings.IndexAny(rest, "/?"); i >= 0 {
		rest = rest[i:]
	} else {
		rest = ""
	}
	origin = u.Scheme + "://" + net.JoinHostPort(host, port)
	if short, usual := strings.CutSuffix(origin, map[string]string{"http": ":80", "https": ":443"}[u.Scheme]); usual {
		origin = short
	}
	return origin, rest, true
}

func refusal(err error) bool {
	return errors.Is(err, ErrClosed) || errors.Is(err, ErrNotJoined) || errors.Is(err, ErrOff)
}
