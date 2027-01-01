package people

import (
	"context"
	"slices"

	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

// accounts fills in the accounts of all of these people, in the order of the apps.
func (p *People) accounts(ctx context.Context, all []Person, logins []db.PersonLoginsAllRow) error {
	type key struct{ person, app string }
	ids, given := []string{}, map[key]int64{}
	for _, o := range all {
		ids = append(ids, o.Apps...)
	}
	for _, l := range logins {
		ids, given[key{l.Person, l.App}] = append(ids, l.App), l.GoodAt
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 {
		return nil
	}
	how, err := p.d.Apps.Accounts(ctx, ids)
	if err != nil {
		return err
	}
	for i := range all {
		o := &all[i]
		for _, app := range ids {
			good, has := given[key{o.ID, app}]
			if state := stateOf(how[app], good, has, slices.Contains(o.Apps, app)); state != "" {
				o.Accounts = append(o.Accounts, PersonAccount{App: app, State: state})
			}
		}
	}
	return nil
}

// stateOf reads when a kept sign-in turned out good: 0 is one the owner typed that is not joined, less is one Popcan has not made.
func stateOf(how Accounts, good int64, has, may bool) AccountState {
	switch {
	case has && how.Make && good == store.LoginTaken:
		return AccountTaken
	case !has && may && how.On, has && how.Make && good != 0:
		return AccountItself
	case !has:
		return ""
	case how.Ask && good > 0:
		return AccountJoined
	case how.Ask && how.On:
		return AccountApart
	}
	return AccountGiven
}
