package serverapps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// cannotRun is the first code of a program that did not run or was ended, which no program gives as its answer.
const cannotRun = 126

func (m *Manager) programs(r record) func(ctx context.Context, c run.Command) (run.Result, error) {
	return func(ctx context.Context, c run.Command) (run.Result, error) {
		rt, err := m.o.Runtimes.Apps(ctx, r.Machine)
		if err != nil {
			return run.Result{}, err
		}
		return rt.Do(ctx, r.ID, r.Placement, c)
	}
}

// runs is a program in a container of the app. What it printed may be a secret, so no error has it.
func (s *session) runs(ctx context.Context, x spec.Run, words map[string]string) (answered, bool, error) {
	name := named(spec.Step{Run: &x})
	if s.programs == nil {
		return answered{}, false, shelf.ErrShelf
	}
	fill := fillWith(words)
	c := run.Command{Service: x.Service, User: x.User, Args: make([]string, len(x.Args)), Input: fill(x.Input)}
	if spec.IsObject(x.Input) {
		_, _, c.Input = shelf.Request{Body: x.Input}.Filled(words, s.given...)
	}
	for i, a := range x.Args {
		if c.Args[i] = fill(a); strings.HasPrefix(c.Args[i], "-") && !strings.HasPrefix(a, "-") {
			return answered{}, false, fmt.Errorf("%s: a word would be taken for an option: %w", name, errUnlike)
		}
	}
	res, err := s.programs(ctx, c)
	switch {
	case errors.Is(err, run.ErrInvalid):
		return answered{}, false, fmt.Errorf("%s: %w: %w", name, errUnlike, err)
	case err != nil:
		return answered{}, false, fmt.Errorf("%s: %w: %w", name, errSilent, err)
	}
	return answered{status: res.Exit, body: res.Out, heads: http.Header{}, more: res.More}, slices.Contains(x.Exit, res.Exit), nil
}

// merges changes a document of the app. One that has none of the texts of When stays, and is the answer then.
func (s *session) merges(ctx context.Context, q spec.Step, words map[string]string) (answered, bool, error) {
	m := *q.Merge
	s.guest.words = words
	get := shelf.Request{Method: http.MethodGet, Path: m.Path, Heads: q.Heads, Status: http.StatusOK}
	was, err := s.ask(ctx, get)
	if err != nil || was.status != get.Status {
		return was, false, err
	}
	if _, err := object(was.body); err != nil {
		return answered{}, false, fmt.Errorf("GET %s: %w", m.Path, err)
	}
	if len(m.When) > 0 && !slices.ContainsFunc(m.When, func(x string) bool { return answersTo(spec.Step{Has: []string{x}}, was, words) == nil }) {
		return was, true, nil
	}
	put := shelf.Request{Method: q.Method, Path: m.Put, Heads: q.Heads, Body: m.With, Status: q.Status}
	if put.Path == "" {
		put.Path = m.Path
	}
	path, heads, with := put.Filled(words, s.given...)
	doc, err := merged(was.body, with)
	if err != nil {
		return answered{}, false, fmt.Errorf("GET %s: %w", m.Path, err)
	}
	a, err := s.sends(ctx, put, path, heads, doc)
	return a, a.status == q.Status, err
}

// merged lays a JSON object over another as RFC 7396 says. Numbers stay as they were written.
func merged(doc, with string) (string, error) {
	to, err := object(doc)
	if err != nil {
		return "", err
	}
	from, err := object(with)
	if err != nil {
		return "", err
	}
	out := strings.Builder{}
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	err = e.Encode(overlaid(to, from))
	return out.String(), err
}

func object(text string) (map[string]any, error) {
	d, out := json.NewDecoder(strings.NewReader(text)), map[string]any(nil)
	d.UseNumber()
	if d.Decode(&out) != nil || out == nil {
		return nil, fmt.Errorf("no JSON object: %w", errUnlike)
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("more than a JSON object: %w", errUnlike)
	}
	return out, nil
}

func overlaid(to, from map[string]any) map[string]any {
	for k, v := range from {
		x, deeper := v.(map[string]any)
		switch {
		case v == nil:
			delete(to, k)
		case deeper:
			in, _ := to[k].(map[string]any)
			if in == nil {
				in = map[string]any{}
			}
			to[k] = overlaid(in, x)
		default:
			to[k] = v
		}
	}
	return to
}
