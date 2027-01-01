package toolbox

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/popcan-app/popcan/internal/wallet"
)

const (
	stripOffers = 5
	// maxStrips keeps the pictures of the strips within those one card carries.
	maxStrips   = 4
	wholeOffers = 3
	offersPage  = 200
)

type walletListArgs struct {
	Kind     string `json:"kind"`
	Parent   string `json:"parent"`
	Type     string `json:"type"`
	Category string `json:"category"`
	Q        string `json:"q"`
	Ready    bool   `json:"ready"`
	Ended    bool   `json:"ended"`
	Cursor   string `json:"cursor"`
	Limit    int    `json:"limit"`
}

func (a walletListArgs) filtered() bool {
	return a.Type != "" || a.Category != "" || a.Q != "" || a.Ready
}

// offerRow is an offer as a list of hundreds tells it. The pictures and the long texts stay out.
type offerRow struct {
	ID        string `json:"id"`
	Key       string `json:"key,omitempty"`
	Card      string `json:"card,omitempty"`
	Title     string `json:"title"`
	Subtitle  string `json:"subtitle,omitempty"`
	Type      string `json:"type,omitempty"`
	Category  string `json:"category,omitempty"`
	Price     string `json:"price,omitempty"`
	OldPrice  string `json:"oldPrice,omitempty"`
	Discount  int    `json:"discount,omitempty"`
	Badge     string `json:"badge,omitempty"`
	Points    int    `json:"points,omitempty"`
	Progress  int    `json:"progress,omitempty"`
	State     string `json:"state,omitempty"`
	CanTurnOn bool   `json:"canTurnOn,omitempty"`
	Personal  bool   `json:"personal,omitempty"`
	From      int64  `json:"from,omitempty"`
	Deadline  int64  `json:"deadline,omitempty"`
	Status    string `json:"status,omitempty"`
	Number    string `json:"number,omitempty"`
	CodeValue string `json:"codeValue,omitempty"`
}

func offerRowOf(it wallet.WalletItem) offerRow {
	d := it.Data
	r := offerRow{
		ID: it.ID, Key: it.Key, Title: it.Title, Subtitle: it.Subtitle, Type: d.Type, Category: d.Category, Price: d.Price, OldPrice: d.OldPrice,
		Discount: d.Discount, Badge: d.Badge, Points: d.Points, Progress: d.Progress, State: d.State, Personal: d.Personal, From: d.From,
		Deadline: it.Deadline, Number: it.Number, CodeValue: it.CodeValue,
	}
	if it.Status != "active" {
		r.Status = it.Status
	}
	return r
}

type namedCount struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type offersView struct {
	Card       string         `json:"card"`
	Title      string         `json:"title"`
	Total      int            `json:"total"`
	All        int            `json:"all"`
	Ready      int            `json:"ready"`
	CanTurnOn  int            `json:"canTurnOn"`
	Types      map[string]int `json:"types,omitempty"`
	Categories []namedCount   `json:"categories,omitempty"`
	Items      []any          `json:"items"`
	Next       string         `json:"next,omitempty"`
}

// liveOffers are the offers of a card with everything the tiles leave out.
func (d Deps) liveOffers(ctx context.Context, card string) (map[string]wallet.WalletItem, error) {
	out := map[string]wallet.WalletItem{}
	for cursor := ""; ; {
		l, err := d.Wallet.List(ctx, wallet.KindOffer, card, cursor, offersPage, true)
		if err != nil {
			return nil, err
		}
		for _, it := range l.Items {
			if !it.Paused {
				out[it.ID] = it
			}
		}
		if cursor = l.Next; cursor == "" {
			return out, nil
		}
	}
}

func (d Deps) listOffers(ctx context.Context, c Caller, in walletListArgs) (Result, error) {
	if in.Parent == "" || in.Ended {
		if in.filtered() {
			return Result{}, fmt.Errorf("%w: type, category, q and ready take the parent and go without ended", ErrArgs)
		}
		return d.listPlainOffers(ctx, c, in)
	}
	from := 0
	if in.Cursor != "" {
		n, err := strconv.Atoi(in.Cursor)
		if err != nil || n < 0 {
			return Result{}, fmt.Errorf("%w: cursor is next of the last answer", ErrArgs)
		}
		from = n
	}
	card, err := d.Wallet.Get(ctx, in.Parent)
	if err != nil {
		return Result{}, err
	}
	r, err := d.Wallet.Offers(ctx, in.Parent, wallet.OffersQuery{Type: in.Type, Category: in.Category, Q: in.Q, Ready: in.Ready, Offset: from, Limit: min(in.Limit, 100)})
	if err != nil {
		return Result{}, err
	}
	full, err := d.liveOffers(ctx, in.Parent)
	if err != nil {
		return Result{}, err
	}
	v := offersView{Card: card.ID, Title: card.Title, Total: r.Total, All: r.All, Ready: r.Ready, CanTurnOn: r.CanTurnOn, Items: []any{}}
	if from == 0 {
		v.Types = map[string]int{}
		for _, t := range r.Types {
			v.Types[t.ID] = t.Count
		}
		for _, k := range r.Categories {
			v.Categories = append(v.Categories, namedCount{k.ID, categoryOf(card, k.ID).Name, k.Count})
		}
	}
	if to := from + len(r.Items); len(r.Items) > 0 && to < r.Total {
		v.Next = strconv.Itoa(to)
	}
	var items []wallet.WalletItem
	for _, o := range r.Items {
		it, ok := full[o.ID]
		if !ok {
			continue
		}
		it = it.SeenBy(c.widgetOwner())
		items = append(items, it)
		if r.Total <= wholeOffers {
			v.Items = append(v.Items, it)
			continue
		}
		row := offerRowOf(it)
		row.CanTurnOn = o.CanTurnOn
		v.Items = append(v.Items, row)
	}
	res, err := jsonText(v)
	if err != nil {
		return Result{}, err
	}
	return d.withWalletCard(ctx, res, walletShown{items: items, next: v.Next, shop: &card, category: in.Category, total: r.Total})
}

func (d Deps) listPlainOffers(ctx context.Context, c Caller, in walletListArgs) (Result, error) {
	l, err := d.Wallet.List(ctx, wallet.KindOffer, in.Parent, in.Cursor, in.Limit, !in.Ended)
	if err != nil {
		return Result{}, err
	}
	rows, items := []offerRow{}, []wallet.WalletItem{}
	for _, it := range l.Items {
		if it.Paused {
			continue
		}
		it = it.SeenBy(c.widgetOwner())
		row := offerRowOf(it)
		row.Card = it.ParentID
		rows, items = append(rows, row), append(items, it)
	}
	res, err := jsonText(struct {
		Items []offerRow `json:"items"`
		Next  string     `json:"next,omitempty"`
	}{rows, l.Next})
	if err != nil {
		return Result{}, err
	}
	return d.withWalletCard(ctx, res, walletShown{items: items, next: l.Next})
}

func categoryOf(card wallet.WalletItem, id string) wallet.WalletCategory {
	if i := slices.IndexFunc(card.Data.Categories, func(k wallet.WalletCategory) bool { return k.ID == id }); i >= 0 {
		return card.Data.Categories[i]
	}
	return wallet.WalletCategory{}
}

// shopOf is what the card of the chat says of a loyalty card's offers and purchases.
func (d Deps) shopOf(ctx context.Context, card wallet.WalletItem, strip bool) ([]walletCardOffer, *walletCardCounts) {
	r, err := d.Wallet.Offers(ctx, card.ID, wallet.OffersQuery{Limit: stripOffers})
	if err != nil {
		return nil, nil
	}
	n := &walletCardCounts{Offers: r.All, Ready: r.Ready, CanTurnOn: r.CanTurnOn}
	if t := card.Table; t != nil && t.Inline && d.Purchases != nil {
		n.Purchases = d.Purchases(ctx, *t)
	}
	if *n == (walletCardCounts{}) {
		return nil, nil
	}
	var out []walletCardOffer
	for _, o := range r.Items {
		if strip {
			out = append(out, walletCardOffer{ID: o.ID, Title: o.Title, Picture: cmp.Or(o.Image, categoryOf(card, o.Category).Image), Badge: o.Badge, Price: o.Price, OldPrice: o.OldPrice, Discount: o.Discount})
		}
	}
	return out, n
}

// walletItemText is an item as the text answer tells it: the categories without their pictures, and how many offers.
type walletItemText struct {
	wallet.WalletItem
	Counts *walletCardCounts `json:"counts,omitempty"`
}

func (d Deps) itemTexts(ctx context.Context, items []wallet.WalletItem) []walletItemText {
	out := make([]walletItemText, 0, len(items))
	for _, it := range items {
		x := walletItemText{WalletItem: it}
		if it.Kind == wallet.KindCard {
			_, x.Counts = d.shopOf(ctx, it, false)
			x.Data.Categories = slices.Clone(it.Data.Categories)
			for i := range x.Data.Categories {
				x.Data.Categories[i].Image = ""
			}
		}
		out = append(out, x)
	}
	return out
}
