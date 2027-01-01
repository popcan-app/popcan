package wallet

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	offersLimit = 48
	maxOffersAt = 100
)

const defaultOfferType = "product"

var OfferTypes = []string{defaultOfferType, "coupon", "challenge", "points", "ticket"}

type OffersQuery struct {
	Type, Category, Q, Sort string
	Ready                   bool
	Offset, Limit           int
}

// WalletOffer is an offer as a tile shows it; wallet-get has the whole.
type WalletOffer struct {
	ID        string `json:"id"`
	Key       string `json:"key,omitempty"`
	Title     string `json:"title"`
	Subtitle  string `json:"subtitle,omitempty"`
	Type      string `json:"type" enum:"product,coupon,challenge,points,ticket"`
	Category  string `json:"category,omitempty"`
	Image     string `json:"image,omitempty"`
	Color     string `json:"color,omitempty"`
	Badge     string `json:"badge,omitempty"`
	Price     string `json:"price,omitempty"`
	OldPrice  string `json:"oldPrice,omitempty"`
	Discount  int    `json:"discount,omitempty"`
	Points    int    `json:"points,omitempty"`
	Progress  int    `json:"progress,omitempty"`
	State     string `json:"state,omitempty" enum:"on,off"`
	Personal  bool   `json:"personal,omitempty"`
	From      int64  `json:"from,omitempty"`
	Deadline  int64  `json:"deadline,omitempty"`
	Status    string `json:"status" enum:"active,done,later,expired,archived"`
	CanTurnOn bool   `json:"canTurnOn,omitempty" doc:"It is off and wallet-act with activate turns it on"`
	HasCode   bool   `json:"hasCode,omitempty" doc:"It has a code of its own to show at the till"`
}

type WalletOfferCount struct {
	ID    string `json:"id"`
	Count int    `json:"count"`
}

type WalletOffers struct {
	Items      []WalletOffer      `json:"items"`
	Total      int                `json:"total" doc:"How many match the whole request"`
	All        int                `json:"all" doc:"Live offers of the card, whatever was asked for"`
	Ready      int                `json:"ready" doc:"Of all: on, personal, or to be turned on"`
	CanTurnOn  int                `json:"canTurnOn" doc:"Of all: those that can be turned on"`
	Types      []WalletOfferCount `json:"types" doc:"Matches of q and ready for each type; a type without any is left out"`
	Categories []WalletOfferCount `json:"categories" doc:"Matches of q, ready and type for each category, in the order of the card"`
}

func tileOf(it WalletItem, now int64) WalletOffer {
	d := it.Data
	return WalletOffer{
		ID: it.ID, Key: it.Key, Title: it.Title, Subtitle: it.Subtitle, Type: cmp.Or(d.Type, defaultOfferType), Category: d.Category,
		Image: d.Image, Color: it.Color, Badge: d.Badge, Price: d.Price, OldPrice: d.OldPrice, Discount: d.Discount, Points: d.Points,
		Progress: d.Progress, State: d.State, Personal: d.Personal, From: d.From, Deadline: it.Deadline, Status: it.Status,
		CanTurnOn: d.State == "off" && d.From <= now && it.Status != "done" && slices.Contains(it.Actions, "activate"),
		HasCode:   it.Number != "" || it.CodeValue != "",
	}
}

func (o WalletOffer) ready(now int64) bool {
	return o.From <= now && o.Status != "done" && (o.CanTurnOn || o.State == "on" || o.Personal)
}

func (o WalletOffer) rank() int {
	switch {
	case o.CanTurnOn:
		return 0
	case o.State == "on":
		return 1
	}
	return 2
}

func first(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	}
	return 1
}

func ends(o WalletOffer) int64 {
	if o.Deadline == 0 {
		return math.MaxInt64
	}
	return o.Deadline
}

func compareOffers(q OffersQuery, now int64) func(a, b WalletOffer) int {
	return func(a, b WalletOffer) int {
		name := cmp.Or(strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)), strings.Compare(a.ID, b.ID))
		discount, end := cmp.Compare(b.Discount, a.Discount), cmp.Compare(ends(a), ends(b))
		c := first(a.From <= now, b.From <= now)
		if q.Ready {
			c = cmp.Or(c, cmp.Compare(a.rank(), b.rank()))
		}
		switch q.Sort {
		case "name":
			return cmp.Or(c, name)
		case "ends":
			return cmp.Or(c, end, discount, name)
		case "discount":
			return cmp.Or(c, discount, end, name)
		}
		return cmp.Or(c, first(a.Personal, b.Personal), discount, end, name)
	}
}

// Offers answers the live offers of a card. One whose end has passed is not live, whatever its status says.
func (s *Service) Offers(ctx context.Context, card string, q OffersQuery) (WalletOffers, error) {
	c, err := s.row(ctx, card)
	if err != nil {
		return WalletOffers{}, err
	}
	if c.Kind != string(KindCard) {
		return WalletOffers{}, invalid("only a card has offers")
	}
	now := s.now().Unix()
	rows, err := s.st.Q.WalletLiveOffers(ctx, db.WalletLiveOffersParams{ParentID: card, Now: now})
	if err != nil {
		return WalletOffers{}, err
	}
	out := WalletOffers{Items: []WalletOffer{}, Types: []WalletOfferCount{}, Categories: []WalletOfferCount{}}
	types, categories := map[string]int{}, map[string]int{}
	words := strings.ToLower(strings.TrimSpace(q.Q))
	type source struct{ kind, owner, pkg string }
	paused := map[source]bool{}
	for _, r := range rows {
		from := source{r.ByKind, r.ExtOwner, r.Package}
		off, asked := paused[from]
		if !asked {
			off = s.isPaused(ctx, from.kind, from.owner, from.pkg)
			paused[from] = off
		}
		o := tileOf(toItem(r), now)
		o.CanTurnOn = o.CanTurnOn && !off
		ready := o.ready(now)
		out.All++
		if ready {
			out.Ready++
		}
		if o.CanTurnOn {
			out.CanTurnOn++
		}
		if q.Ready && !ready || !strings.Contains(strings.ToLower(o.Title+" "+o.Subtitle), words) {
			continue
		}
		types[o.Type]++
		if q.Type != "" && o.Type != q.Type {
			continue
		}
		categories[o.Category]++
		if q.Category != "" && o.Category != q.Category {
			continue
		}
		out.Items = append(out.Items, o)
	}
	for _, t := range OfferTypes {
		if types[t] > 0 {
			out.Types = append(out.Types, WalletOfferCount{ID: t, Count: types[t]})
		}
	}
	for _, k := range toItem(c).Data.Categories {
		if categories[k.ID] > 0 {
			out.Categories = append(out.Categories, WalletOfferCount{ID: k.ID, Count: categories[k.ID]})
		}
	}
	out.Total = len(out.Items)
	slices.SortFunc(out.Items, compareOffers(q, now))
	from := min(max(q.Offset, 0), out.Total)
	out.Items = out.Items[from:min(from+min(cmp.Or(max(q.Limit, 0), offersLimit), maxOffersAt), out.Total)]
	return out, nil
}
