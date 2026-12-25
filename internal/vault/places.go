package vault

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/msgscan"
)

// PasskeyPlace is a login a new passkey may be saved in.
type PasskeyPlace struct {
	ID       string
	Name     string
	Username string
	// Fits says that the login is of the same user name and of the passkey's site or a site below it.
	Fits bool
}

// PasskeyPlaces lists the logins of the site a new passkey is for, those that fit first. A login of other profiles than
// the one that asks is no place for it.
func (s *Service) PasskeyPlaces(ctx context.Context, rpID, username string, user int) ([]PasskeyPlace, error) {
	all, _, err := s.loginViews(ctx, s.st.Q)
	if err != nil {
		return nil, err
	}
	rpID = strings.ToLower(rpID)
	site := cmp.Or(msgscan.Site(rpID), rpID)
	out := []PasskeyPlace{}
	for _, v := range all {
		at := slices.ContainsFunc(v.hosts, func(h string) bool { return under(h, rpID) }) || slices.Contains(v.rps, rpID)
		if !at && !slices.ContainsFunc(v.hosts, func(h string) bool { return msgscan.Site(h) == site }) || v.Passkeys >= maxPasskeysOf || !offeredIn(profilesOf(v.apps), user) {
			continue
		}
		name := cmp.Or(v.Username, v.Email)
		out = append(out, PasskeyPlace{ID: v.ID, Name: v.Name, Username: name, Fits: at && username != "" && strings.EqualFold(name, username)})
	}
	slices.SortStableFunc(out, func(a, b PasskeyPlace) int {
		return cmp.Or(cmp.Compare(b2i(b.Fits), b2i(a.Fits)), cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	return out, nil
}
