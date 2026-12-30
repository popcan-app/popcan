package serverapps

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"maps"
	"slices"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const maxSecret = 8 << 10

// values are the passwords of an app that are still in the Stash, by name. gone are those somebody deleted there.
func (m *Manager) values(ctx context.Context, app string) (have map[string]string, gone map[string]bool, err error) {
	rows, err := m.o.Store.Q.ServerAppSecrets(ctx, app)
	if err != nil {
		return nil, nil, err
	}
	have, gone = map[string]string{}, map[string]bool{}
	for _, r := range rows {
		v, err := m.o.Secrets.Value(ctx, r.Secret, reader)
		switch {
		case errors.Is(err, secrets.ErrNotFound):
			gone[r.Name] = true
		case err != nil:
			return nil, nil, err
		default:
			have[r.Name] = v
		}
	}
	return have, gone, nil
}

func (m *Manager) secretsOf(ctx context.Context, app string, p spec.Plan) ([]ServerAppSecret, error) {
	have, gone, err := m.values(ctx, app)
	if err != nil {
		return nil, err
	}
	out := []ServerAppSecret{}
	for _, s := range p.Secrets {
		_, given := have[s.Name]
		out = append(out, ServerAppSecret{Name: s.Name, Ask: s.Ask, Given: given, Gone: gone[s.Name]})
	}
	return out, nil
}

// lacks says whether a password is missing that Popcan cannot make: one the file asks for, or one it had made that is
// gone from the Stash, because the data of the app knows the old one.
func (m *Manager) lacks(ctx context.Context, app string, p spec.Plan, coming map[string]string) (bool, error) {
	have, gone, err := m.values(ctx, app)
	if err != nil {
		return false, err
	}
	for _, s := range p.Secrets {
		_, given := have[s.Name]
		_, comes := coming[s.Name]
		if !given && !comes && (s.Ask != "" || gone[s.Name]) {
			return true, nil
		}
	}
	return false, nil
}

func (m *Manager) keep(ctx context.Context, p spec.Plan, name, value string, by secrets.Actor) error {
	rows, err := m.o.Store.Q.ServerAppSecrets(ctx, p.App)
	if err != nil {
		return err
	}
	id := ""
	for _, r := range rows {
		if r.Name == name {
			id = r.Secret
		}
	}
	s := secrets.Secret{Kind: secrets.KindPassword, Name: textcap.Line(p.Title, 80) + " " + name, Value: value, Private: true, By: by}
	for _, x := range p.Secrets {
		if x.Name == name && p.Admin != nil && p.Admin.Password == x.Ref {
			s.Username = p.Admin.Login
		}
	}
	now, err := m.o.Secrets.Put(ctx, id, s)
	if id != "" && errors.Is(err, secrets.ErrNotFound) {
		now, err = m.o.Secrets.Put(ctx, "", s)
	}
	if err != nil {
		return err
	}
	return m.o.Store.Q.ServerAppSecretPut(ctx, db.ServerAppSecretPutParams{App: p.App, Name: name, Secret: now})
}

func (m *Manager) take(ctx context.Context, p spec.Plan, given map[string]string) error {
	if len(given) > MaxSecrets {
		return ErrInvalid
	}
	names := slices.Sorted(maps.Keys(given))
	for _, name := range names {
		v := given[name]
		known := slices.ContainsFunc(p.Secrets, func(s spec.Secret) bool { return s.Name == name })
		if !known || v == "" || len(v) > maxSecret || !utf8.ValidString(v) || slices.Contains([]byte(v), 0) {
			return ErrInvalid
		}
	}
	for _, name := range names {
		if err := m.keep(ctx, p, name, given[name], secrets.Actor{}); err != nil {
			return err
		}
	}
	return nil
}

func made(kind string) string {
	if kind != spec.MakeKey {
		return rand.Text()
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (m *Manager) makeSecrets(ctx context.Context, p spec.Plan, by secrets.Actor) error {
	have, _, err := m.values(ctx, p.App)
	if err != nil {
		return err
	}
	for _, s := range p.Secrets {
		if _, ok := have[s.Name]; ok || s.Make == "" {
			continue
		}
		if err := m.keep(ctx, p, s.Name, made(s.Make), by); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) ShowSecret(ctx context.Context, app, name string) (string, error) {
	rows, err := m.o.Store.Q.ServerAppSecrets(ctx, app)
	if err != nil {
		return "", err
	}
	for _, r := range rows {
		if r.Name == name {
			v, err := m.o.Shown.Value(ctx, r.Secret, reader)
			if errors.Is(err, secrets.ErrNotFound) {
				err = ErrNotFound
			}
			return v, err
		}
	}
	return "", ErrNotFound
}

// forget deletes everything about an app but its place in the list of names. It can be repeated.
func (m *Manager) forget(ctx context.Context, app string) error {
	q := m.o.Store.Q
	rows, err := q.ServerAppSecrets(ctx, app)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := m.o.Secrets.Delete(ctx, r.Secret); err != nil {
			return err
		}
		if _, err := q.ServerAppSecretDelete(ctx, db.ServerAppSecretDeleteParams{App: app, Name: r.Name}); err != nil {
			return err
		}
	}
	logins, err := q.PersonLoginsOfApp(ctx, app)
	if err != nil {
		return err
	}
	for _, l := range logins {
		if err := m.o.Secrets.Delete(ctx, l.Secret); err != nil {
			return err
		}
		if _, err := q.PersonLoginDelete(ctx, db.PersonLoginDeleteParams{Person: l.Person, App: app}); err != nil {
			return err
		}
	}
	if err := m.o.Files.Remove(ctx, app); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if err := m.forgetUpdates(ctx, app); err != nil {
		return err
	}
	m.forgetOpenings(app)
	if err := m.forgetSetup(ctx, app); err != nil {
		return err
	}
	_, err = q.ServerAppDelete(ctx, app)
	return err
}
