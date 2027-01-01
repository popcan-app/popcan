package wallet

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode"

	"github.com/popcan-app/popcan/internal/store/db"
)

const skillPrefix = "skill:"

// shop is what tells cards of one app apart.
type shop struct {
	pkg, number string
	profile     int64
}

func bare(number string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, number)
}

func shopOf(in WalletInput) shop {
	return shop{pkg: deref(in.Package), number: bare(in.Number), profile: int64(in.Profile)}
}

func (a shop) sameApp(b shop) bool { return a.pkg != "" && a.pkg == b.pkg && a.profile == b.profile }

func (a shop) sameNumber(b shop) bool { return a.number != "" && a.number == b.number }

// matches compares by the app, or by the number when one of the cards names none.
func (a shop) matches(b shop) bool {
	if a.pkg != "" && b.pkg != "" {
		return a.sameApp(b)
	}
	return a.sameNumber(b)
}

func rowShop(r db.WalletItem) shop {
	return shop{pkg: r.Package, number: bare(r.Number), profile: r.Profile}
}

func byAgent(r db.WalletItem) bool {
	return slices.Contains([]string{"agent", "mcp", "task"}, r.ByKind) && !strings.HasPrefix(r.ExtOwner, skillPrefix) && !strings.HasPrefix(r.ExtOwner, "owner:")
}

// cardToTake finds the card an agent put in by hand for the app of a card a skill has not drawn before. Without others of
// the app, alone, one card is enough; else its number decides.
func cardToTake(ctx context.Context, q *db.Queries, owner string, in Keyed, alone bool) (*db.WalletItem, error) {
	if in.Kind != KindCard || !strings.HasPrefix(owner, skillPrefix) {
		return nil, nil
	}
	cards, err := q.WalletCards(ctx)
	if err != nil {
		return nil, err
	}
	want := shopOf(in.WalletInput)
	var found []db.WalletItem
	for _, r := range cards {
		switch {
		case r.ExtOwner == owner:
			alone = alone && !want.sameApp(rowShop(r))
		case byAgent(r) && want.sameApp(rowShop(r)):
			found = append(found, r)
		}
	}
	for i := range found {
		if want.sameNumber(rowShop(found[i])) {
			return &found[i], nil
		}
	}
	if len(found) == 1 && alone {
		return &found[0], nil
	}
	return nil, nil
}

// take gives a card, and the offers agents added to it, to another owner. Offers without a free key get one of their own.
func take(ctx context.Context, q *db.Queries, r db.WalletItem, owner, key string) error {
	if n, err := q.WalletTake(ctx, db.WalletTakeParams{ExtOwner: owner, ExtKey: key, ID: r.ID, FromOwner: r.ExtOwner}); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	kids, err := q.WalletAgentsChildren(ctx, r.ID)
	if err != nil {
		return err
	}
	for _, k := range kids {
		used, err := keyOf(ctx, q, owner, k.ExtKey)
		if err != nil {
			return err
		}
		if k.ExtKey == "" || used != nil {
			k.ExtKey = "taken:" + k.ID
		}
		if _, err := q.WalletTake(ctx, db.WalletTakeParams{ExtOwner: owner, ExtKey: k.ExtKey, ID: k.ID, FromOwner: k.ExtOwner}); err != nil {
			return err
		}
	}
	return nil
}

// keeper finds the card a skill keeps for the app of a card somebody else wants to add.
func keeper(ctx context.Context, q *db.Queries, owner string, in Keyed, by WalletActor) (*db.WalletItem, error) {
	if in.Kind != KindCard || by.Kind == "you" || strings.HasPrefix(owner, skillPrefix) {
		return nil, nil
	}
	cards, err := q.WalletCards(ctx)
	if err != nil {
		return nil, err
	}
	want := shopOf(in.WalletInput)
	cards = slices.DeleteFunc(cards, func(r db.WalletItem) bool {
		return !strings.HasPrefix(r.ExtOwner, skillPrefix) || !want.matches(rowShop(r))
	})
	if len(cards) == 0 {
		return nil, nil
	}
	i := max(slices.IndexFunc(cards, func(r db.WalletItem) bool { return want.sameNumber(rowShop(r)) }), 0)
	return &cards[i], nil
}

func keptBy(r db.WalletItem) string {
	slug, _ := strings.CutPrefix(r.ExtOwner, skillPrefix)
	return cmp.Or(slug, r.ByName)
}
