package toolbox

import (
	"cmp"
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/cards"
	"github.com/popcan-app/popcan/internal/wallet"
)

const (
	walletPath       = "/wallet"
	maxWalletCard    = 12
	maxWalletPairs   = 6
	maxPrintedNumber = 40
	minHiddenCode    = 3
	hiddenCode       = "•••"
	assetPrefix      = "asset:"
	walletCardNote   = "The card shows the owner the first 12 of these items. Codes and numbers other than a loyalty card's are only in the text answer and in Popcan."
)

type walletCardPair struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// walletCardOffer is an offer in the strip under a loyalty card.
type walletCardOffer struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Picture  string `json:"picture,omitempty"`
	Badge    string `json:"badge,omitempty"`
	Price    string `json:"price,omitempty"`
	OldPrice string `json:"oldPrice,omitempty"`
	Discount int    `json:"discount,omitempty"`
}

type walletCardCounts struct {
	Offers    int `json:"offers"`
	Ready     int `json:"ready"`
	CanTurnOn int `json:"canTurnOn"`
	Purchases int `json:"purchases,omitempty"`
}

// walletCardShop is the card whose offers the answer lists.
type walletCardShop struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Category string `json:"category,omitempty"`
}

type walletCardItem struct {
	ID           string             `json:"id"`
	Key          string             `json:"key,omitempty"`
	Kind         wallet.Kind        `json:"kind"`
	Title        string             `json:"title"`
	Subtitle     string             `json:"subtitle,omitempty"`
	App          string             `json:"app,omitempty"`
	Color        string             `json:"color,omitempty"`
	Paint        string             `json:"paint,omitempty"`
	Picture      string             `json:"picture,omitempty"`
	Status       string             `json:"status"`
	Balance      string             `json:"balance,omitempty"`
	Unit         string             `json:"unit,omitempty"`
	BalanceValue string             `json:"balanceValue,omitempty"`
	Deadline     int64              `json:"deadline,omitempty"`
	Tier         string             `json:"tier,omitempty"`
	Badge        string             `json:"badge,omitempty"`
	Headline     string             `json:"headline,omitempty"`
	Total        string             `json:"total,omitempty"`
	Price        string             `json:"price,omitempty"`
	Note         string             `json:"note,omitempty"`
	Stamps       []int              `json:"stamps,omitempty"`
	Steps        []string           `json:"steps,omitempty"`
	Step         int                `json:"step,omitempty"`
	Fields       []walletCardPair   `json:"fields,omitempty"`
	Number       string             `json:"number,omitempty"`
	Code         *wallet.WalletCode `json:"code,omitempty"`
	Type         string             `json:"type,omitempty"`
	Category     string             `json:"category,omitempty"`
	OldPrice     string             `json:"oldPrice,omitempty"`
	Discount     int                `json:"discount,omitempty"`
	Points       int                `json:"points,omitempty"`
	State        string             `json:"state,omitempty"`
	Personal     bool               `json:"personal,omitempty"`
	From         int64              `json:"from,omitempty"`
	Strip        []walletCardOffer  `json:"strip,omitempty"`
	Counts       *walletCardCounts  `json:"counts,omitempty"`
	// InPopcan: the item has a code or a sealed value this data leaves out.
	InPopcan bool `json:"inPopcan"`
}

type walletCardView struct {
	Items []walletCardItem `json:"items"`
	Shop  *walletCardShop  `json:"shop,omitempty"`
	Total int              `json:"total"`
	More  bool             `json:"more"`
	// Next is the cursor of the text answer: a client may give its model only this data.
	Next   string `json:"next,omitempty"`
	Saved  string `json:"saved,omitempty"`
	ReadAt int64  `json:"readAt"`
	Link   string `json:"link"`
	Note   string `json:"note"`
}

func bare(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

var codeLabel = regexp.MustCompile(`(?i)code|код`)

// codeHider takes an item's codes out of the rest of its words, where a careless writer may have repeated them.
func codeHider(it wallet.WalletItem) func(string) string {
	var codes []string
	for _, c := range []string{it.Number, it.CodeValue} {
		if b := bare(c); len([]rune(b)) >= minHiddenCode {
			codes = append(codes, b)
		}
	}
	return func(s string) string {
		b := bare(s)
		for _, c := range codes {
			if strings.Contains(b, c) {
				return hiddenCode
			}
		}
		return s
	}
}

func walletCardOf(it wallet.WalletItem) walletCardItem {
	d := it.Data
	out := walletCardItem{
		ID: it.ID, Kind: it.Kind, Color: it.Color, Status: it.Status, Deadline: it.Deadline, Stamps: d.Stamps, Step: d.Step,
		InPopcan: it.HasSecret || it.StashSlug != "",
	}
	if it.Look != nil {
		out.Paint, out.Picture = it.Look.Color, it.Look.Icon
	}
	switch it.Kind {
	case wallet.KindCard:
		if d.Logo != "" {
			out.Picture = d.Logo
		}
	case wallet.KindOffer, wallet.KindPromo:
		if d.Image != "" {
			out.Picture = d.Image
		}
	}
	hide := func(s string) string { return s }
	if it.Kind == wallet.KindCard {
		if it.CodeFormat != "none" {
			out.Code = wallet.WithCode(it).Code
		}
		if len([]rune(it.Number)) <= maxPrintedNumber {
			out.Number = it.Number
		}
	} else {
		hide = codeHider(it)
		out.InPopcan = out.InPopcan || it.Number != "" || it.CodeValue != ""
	}
	out.Key = hide(it.Key)
	out.Title, out.Subtitle, out.App = hide(it.Title), hide(it.Subtitle), hide(it.App)
	out.Balance, out.Unit, out.BalanceValue = hide(it.Balance), hide(it.Unit), hide(it.BalanceValue)
	out.Tier, out.Badge, out.Headline, out.Total, out.Price = hide(d.Tier), hide(d.Badge), hide(d.Headline), hide(d.Total), hide(d.Price)
	if it.Kind == wallet.KindOffer {
		out.Type, out.Category, out.OldPrice, out.Discount = d.Type, hide(d.Category), hide(d.OldPrice), d.Discount
		out.Points, out.State, out.Personal, out.From = d.Points, d.State, d.Personal, d.From
	}
	out.Note, _, _ = strings.Cut(hide(d.Note), "\n")
	for _, s := range d.Steps {
		out.Steps = append(out.Steps, hide(s))
	}
	for _, f := range d.Fields {
		if askform.Secret(f.Label) || it.Kind != wallet.KindCard && codeLabel.MatchString(f.Label) {
			out.InPopcan = true
			continue
		}
		if len(out.Fields) < maxWalletPairs {
			out.Fields = append(out.Fields, walletCardPair{Label: hide(f.Label), Value: hide(f.Value)})
		}
	}
	return out
}

type walletShown struct {
	items       []wallet.WalletItem
	next, saved string
	// shop is the card whose offers items are, in category when one was asked for; total counts all that match.
	shop     *wallet.WalletItem
	category string
	total    int
}

func (d Deps) withWalletCard(ctx context.Context, res Result, in walletShown) (Result, error) {
	origin, _ := ctx.Value(originKey{}).(string)
	items := in.items
	v := walletCardView{Items: []walletCardItem{}, Total: max(len(items), in.total), More: in.next != "", Next: in.next, Saved: in.saved, ReadAt: time.Now().Unix(), Link: origin + walletPath, Note: walletCardNote}
	if in.shop != nil {
		v.Shop = &walletCardShop{ID: in.shop.ID, Title: in.shop.Title, Category: categoryOf(*in.shop, in.category).Name}
	}
	var pics []string
	picture := func(ref string) {
		if id, ok := strings.CutPrefix(ref, assetPrefix); ok {
			pics = append(pics, id)
		}
	}
	strips := 0
	room := MaxTextBytes
	for i, it := range items {
		x := walletCardOf(it)
		if in.shop != nil && it.Kind == wallet.KindOffer && it.Data.Image == "" {
			x.Picture = cmp.Or(categoryOf(*in.shop, it.Data.Category).Image, x.Picture)
		}
		if it.Kind == wallet.KindCard && i < maxWalletCard {
			if x.Strip, x.Counts = d.shopOf(ctx, it, strips < maxStrips); len(x.Strip) > 0 {
				strips++
			}
			for _, o := range x.Strip {
				picture(o.Picture)
			}
		}
		if i >= maxWalletCard {
			x.Code = nil
			b, err := json.Marshal(x)
			if err != nil || len(b) > room {
				break
			}
			room -= len(b)
		} else {
			picture(x.Picture)
		}
		v.Items = append(v.Items, x)
	}
	switch {
	case len(items) == 1:
		v.Link += "?item=" + items[0].ID
	case in.shop != nil:
		v.Link += "?item=" + in.shop.ID
	}
	data, err := json.Marshal(v)
	if err != nil {
		return Result{}, err
	}
	res.Card = &Card{Name: cards.Wallet, Data: data, Private: func(ctx context.Context) map[string]any {
		return map[string]any{CardImages: d.cardImages(ctx, pics)}
	}}
	return res, nil
}
