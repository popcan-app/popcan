package serverapps

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/store/db"
)

// LoginAt is the login somebody has in an app, joined when it is that of an account Popcan knows. Else it is made of their
// lasting one, and never one that Popcan knows as somebody else's: an app may let two accounts have one name, and then the
// password of the older one stops working. joining takes an account that is only about to be joined.
func (m *Manager) LoginAt(ctx context.Context, app, person, lasting string, joining bool) (login string, joined bool, err error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return "", false, err
	}
	if r.runs == nil {
		return "", false, ErrNotFound
	}
	own, err := m.owners(ctx, app, r.runs.plan)
	if err != nil && !errors.Is(err, ErrNoSignIn) {
		return "", false, err
	}
	if person == "" && own.login != "" {
		return own.login, true, nil
	}
	all, err := m.o.Store.Q.PersonLoginsOfApp(ctx, app)
	if err != nil {
		return "", false, err
	}
	if i := slices.IndexFunc(all, func(l db.PeopleLogin) bool { return l.Person == person }); i >= 0 {
		if all[i].GoodAt <= 0 && !joining {
			return "", false, oidc.ErrNotJoined
		}
		return all[i].Login, true, nil
	}
	taken := []string{own.login}
	for _, l := range all {
		taken = append(taken, l.Login)
	}
	others, err := m.o.Store.Q.PersonList(ctx)
	if err != nil {
		return "", false, err
	}
	for _, p := range others {
		if p.ID != person {
			taken = append(taken, p.Login)
		}
	}
	base := cmp.Or(lasting, ownersLogin)
	login = base
	for n := 2; slices.ContainsFunc(taken, func(t string) bool { return strings.EqualFold(t, login) }); n++ {
		login = base + strconv.Itoa(n)
	}
	return login, false, nil
}
