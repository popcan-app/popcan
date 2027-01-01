package serverapps

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	// stepFor is how long an app may take for one step of its arrangement.
	stepFor = 2 * time.Minute

	askedAt = "/.popcan/signin"
)

var (
	errUnlike = errors.New("serverapps: the app does not answer as described")
	errSaysNo = fmt.Errorf("it says no: %w", errUnlike)
	errWho    = errors.New("serverapps: the app takes the sign-in with Popcan for somebody else")
	errAsks   = errors.New("serverapps: the app does not ask Popcan at its own address")
)

// session is a browser that signed in to an app, and the words it knows.
type session struct {
	*guest
	words map[string]string
	// programs runs one in a container of the app. A round has none.
	programs func(ctx context.Context, c run.Command) (run.Result, error)
}

// byRecipe signs somebody in with a login and a password. more are words of Popcan, which nothing the app says replaces.
func (m *Manager) byRecipe(ctx context.Context, r record, t shelf.Test, v Visit, login, password string, more map[string]string) (*session, error) {
	words := m.words(r.ID, v, login, password)
	mine := maps.Clone(words)
	g, err := m.guest(r.ID, *r.runs.plan.Web, v.Address, r.InnerHost, words, visitor{client: v.Client, agent: v.Agent})
	if err != nil {
		return nil, err
	}
	g.browser.Timeout = stepFor
	if err := g.follows(ctx, stepsOf(t)); err != nil {
		g.leave()
		return nil, err
	}
	maps.Copy(words, mine)
	maps.Copy(words, more)
	return &session{g, words, m.programs(r)}, nil
}

// asNobody is a session at a page of an app without accounts.
func (m *Manager) asNobody(ctx context.Context, r record, page spec.Web, own, address, last string, secrets map[string]string) (*session, error) {
	inner := ""
	if page.Service == r.runs.plan.Web.Service {
		inner = r.InnerHost
	}
	words := map[string]string{"address": address, "lastaddress": last, "tz": zoneOr(m.o.Zone(ctx))}
	maps.Copy(words, secrets)
	g, err := m.guest(r.ID, page, own, inner, words, visitor{})
	if err != nil {
		return nil, err
	}
	g.browser.Timeout, g.given = stepFor, slices.Collect(maps.Keys(secrets))
	return &session{g, words, m.programs(r)}, nil
}

// pageOf is the page a setting asks, the main one for an empty name.
func pageOf(p spec.Plan, service string) spec.Web {
	for _, x := range p.Pages {
		if x.Service == service {
			return spec.Web{Service: x.Service, Port: x.Port, Host: x.Host}
		}
	}
	return *p.Web
}

// popcanWords are the words of one person at one app, but for the secret of the app, which only the session of the owner knows.
func (m *Manager) popcanWords(ctx context.Context, app, address, last string, w oidc.Who) map[string]string {
	id, _ := m.o.OneSignIn.Client(app)
	sub, _, mail := m.o.OneSignIn.Derived(app, w)
	return map[string]string{
		"address": address, "lastaddress": last, "issuer": oidc.Issuer, "client": id, "sub": sub, "mail": mail, "tz": zoneOr(m.o.Zone(ctx)),
	}
}

func zoneOr(zone string) string {
	if zone == "" {
		return "UTC"
	}
	return zone
}

// round is one sign-in with Popcan as a new browser, which knows nothing of any other.
func (m *Manager) round(ctx context.Context, r record, address, last string, w oidc.Who, from oidc.From, v visitor) (*session, error) {
	p := r.runs.plan
	words := m.popcanWords(ctx, r.ID, address, last, w)
	g, err := m.guest(r.ID, *p.Web, address, r.InnerHost, words, v)
	if err != nil {
		return nil, err
	}
	g.browser.Timeout = stepFor
	s := &session{guest: g, words: words}
	for _, q := range p.OneSignIn.Round {
		if q.Popcan == "" {
			err = s.step(ctx, q, words)
		} else {
			err = m.answers(ctx, r.ID, fillWith(words)(q.Popcan), address, w, from, words)
		}
		if err != nil {
			g.leave()
			return nil, err
		}
	}
	return s, nil
}

// answers is the page of the door, for a question at the very address the app is told to ask at.
func (m *Manager) answers(ctx context.Context, app, to, address string, w oidc.Who, from oidc.From, words map[string]string) error {
	u, err := url.Parse(to)
	if err != nil || !strings.HasPrefix(to, address+askedAt+"?") || u.User != nil {
		return errAsks
	}
	said, err := m.o.OneSignIn.Answer(ctx, app, w, oidc.Asked{Query: u.Query(), At: address, From: from})
	if err != nil {
		return err
	}
	back, err := url.Parse(said)
	if err != nil || !strings.HasPrefix(back.EscapedPath(), "/") {
		return errAsks
	}
	words["back"], words["query"], words["backpath"] = said, back.RawQuery, back.EscapedPath()
	if back.RawQuery != "" {
		words["backpath"] += "?" + back.RawQuery
	}
	words["code"], words["state"] = back.Query().Get("code"), back.Query().Get("state")
	return nil
}

func fillWith(words map[string]string) func(string) string {
	pairs := []string{}
	for k, x := range words {
		pairs = append(pairs, "{"+k+"}", x)
	}
	return strings.NewReplacer(pairs...).Replace
}

// run goes through steps. What they keep is known to the later ones of the same list alone.
func (s *session) run(ctx context.Context, steps []spec.Step) error {
	return s.goes(ctx, steps, maps.Clone(s.words))
}

func (s *session) goes(ctx context.Context, steps []spec.Step, words map[string]string) error {
	for _, q := range steps {
		if q.Unless != nil {
			is, err := s.asksWith(ctx, *q.Unless, maps.Clone(words))
			if err != nil {
				return err
			}
			if is {
				continue
			}
		}
		if err := s.step(ctx, q, words); err != nil {
			return err
		}
	}
	return nil
}

func (s *session) step(ctx context.Context, q spec.Step, words map[string]string) error {
	if q.From != "" {
		return keepWords(q.Keep, words[q.From], words)
	}
	a, good, err := s.does(ctx, q, words)
	if err != nil {
		return err
	}
	if !good {
		return fmt.Errorf("%s: %d: %w", named(q), a.status, errUnlike)
	}
	if err := answersTo(q, a, words); err != nil {
		return fmt.Errorf("%s: %w", named(q), err)
	}
	return nil
}

// does is one step, and whether it ended with the status or the code it names.
func (s *session) does(ctx context.Context, q spec.Step, words map[string]string) (answered, bool, error) {
	switch {
	case q.Run != nil:
		return s.runs(ctx, *q.Run, words)
	case q.Merge != nil:
		return s.merges(ctx, q, words)
	}
	a, err := s.send(ctx, q, words)
	return a, a.status == q.Status, err
}

// named is a step as an error or a log has it, with none of its words filled in.
func named(q spec.Step) string {
	switch {
	case q.Run != nil:
		return "run " + q.Run.Service + " " + q.Run.Args[0]
	case q.Merge != nil:
		return q.Method + " " + cmp.Or(q.Merge.Put, q.Merge.Path)
	}
	return q.Method + " " + q.Path
}

func (s *session) send(ctx context.Context, q spec.Step, words map[string]string) (answered, error) {
	s.guest.words = words
	return s.ask(ctx, shelf.Request{Method: q.Method, Path: q.Path, Heads: q.Heads, Body: q.Body, Form: q.Form, Status: q.Status})
}

// asks says whether the app answers as described. An app that lets nobody ask or has a fault, and a program that could not
// run or printed too much, have said neither yes nor no.
func (s *session) asks(ctx context.Context, q spec.Step) (bool, error) {
	return s.asksWith(ctx, q, maps.Clone(s.words))
}

func (s *session) asksWith(ctx context.Context, q spec.Step, words map[string]string) (bool, error) {
	a, good, err := s.does(ctx, q, words)
	if err != nil {
		return false, err
	}
	if !good {
		if q.Run != nil && a.status >= cannotRun || q.Run == nil && (a.status == http.StatusUnauthorized || a.status == http.StatusForbidden || a.status == http.StatusTooManyRequests || a.status >= http.StatusInternalServerError) {
			return false, fmt.Errorf("%s: %d: %w", named(q), a.status, errUnlike)
		}
		return false, nil
	}
	err = answersTo(q, a, words)
	if err != nil && a.more {
		return false, fmt.Errorf("%s: %w", named(q), err)
	}
	return err == nil, nil
}

func (s *session) who(ctx context.Context, q spec.Step) (string, error) {
	words := maps.Clone(s.words)
	if err := s.step(ctx, q, words); err != nil {
		return "", err
	}
	if words["who"] == "" {
		return "", errUnlike
	}
	return words["who"], nil
}

// answersTo holds an answer of the right status against the rest of a step and keeps its words. The error has nothing of the answer.
func answersTo(q spec.Step, a answered, words map[string]string) error {
	coding := maps.Clone(words)
	for k, x := range coding {
		coding[k] = quoted(x)
	}
	plain, coded := fillWith(words), fillWith(coding)
	has := func(x string) bool {
		p := plain(x)
		return p != "" && (strings.Contains(a.body, p) || strings.Contains(a.body, coded(x)))
	}
	if a.more && len(q.Lacks) > 0 {
		return fmt.Errorf("it printed too much to say what is missing: %w", errUnlike)
	}
	for _, x := range q.Has {
		if !has(x) {
			return fmt.Errorf("%q is missing: %w", x, errSaysNo)
		}
	}
	for _, x := range q.Lacks {
		if has(x) {
			return fmt.Errorf("%q is there: %w", x, errSaysNo)
		}
	}
	if err := keepWords(q.Keep, a.body, words); err != nil {
		return err
	}
	if q.Leads != "" {
		if words[q.Leads] = a.heads.Get("Location"); words[q.Leads] == "" {
			return fmt.Errorf("it leads nowhere: %w", errUnlike)
		}
	}
	return nil
}

// quoted is a text as it stands between the quotes of a JSON string.
func quoted(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}

func keepWords(all map[string]string, body string, words map[string]string) error {
	for name, is := range all {
		re, err := regexp.Compile(is)
		if err != nil {
			return shelf.ErrShelf
		}
		found := re.FindStringSubmatch(body)
		if len(found) < 2 {
			return fmt.Errorf("no %s: %w", name, errUnlike)
		}
		words[name] = found[1]
		if strings.HasPrefix(strings.TrimSpace(body), "<") {
			words[name] = html.UnescapeString(found[1])
		}
	}
	return nil
}
