package vault

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/textcap"
)

const maxPersonaItems = 20

var itemIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

type StashPersonaItem struct {
	ID        string `json:"id" maxLength:"40"`
	Label     string `json:"label,omitempty" maxLength:"80"`
	Value     string `json:"value" maxLength:"500"`
	Sensitive bool   `json:"sensitive,omitempty"`
}

type StashPersonaAddress struct {
	ID         string `json:"id" maxLength:"40"`
	Label      string `json:"label,omitempty" maxLength:"80"`
	Street     string `json:"street" maxLength:"200"`
	PostalCode string `json:"postalCode,omitempty" maxLength:"20"`
	City       string `json:"city,omitempty" maxLength:"100"`
	Region     string `json:"region,omitempty" maxLength:"100"`
	Country    string `json:"country,omitempty" maxLength:"100"`
	Sensitive  bool   `json:"sensitive,omitempty"`
}

type StashPersona struct {
	Name              string                `json:"name" maxLength:"200"`
	Emails            []StashPersonaItem    `json:"emails" maxItems:"20"`
	Phones            []StashPersonaItem    `json:"phones" maxItems:"20"`
	Addresses         []StashPersonaAddress `json:"addresses" maxItems:"20"`
	Birthday          string                `json:"birthday,omitempty" maxLength:"10"`
	BirthdaySensitive bool                  `json:"birthdaySensitive,omitempty"`
	Extra             []StashPersonaItem    `json:"extra" maxItems:"20"`
	Pickups           []StashPersonaItem    `json:"pickups" maxItems:"20" doc:"Pickup points: label is the service, value the point"`
	Preferred         string                `json:"preferred,omitempty" maxLength:"40" doc:"Id of the preferred pickup point"`
}

func itemID(id string, i int, seen map[string]bool) string {
	if !itemIDRe.MatchString(id) || seen[id] {
		id = "i" + strconv.Itoa(i)
		for n := i; seen[id]; n++ {
			id = "i" + strconv.Itoa(n) + "x"
		}
	}
	seen[id] = true
	return id
}

func cleanItems(in []StashPersonaItem) []StashPersonaItem {
	out := make([]StashPersonaItem, 0, min(len(in), maxPersonaItems))
	seen := map[string]bool{}
	for i, it := range in {
		if len(out) == maxPersonaItems {
			break
		}
		out = append(out, StashPersonaItem{
			ID: itemID(it.ID, i, seen), Label: textcap.Line(it.Label, 80), Value: textcap.Line(it.Value, 500), Sensitive: it.Sensitive,
		})
	}
	return out
}

func cleanAddresses(in []StashPersonaAddress) []StashPersonaAddress {
	out := make([]StashPersonaAddress, 0, min(len(in), maxPersonaItems))
	seen := map[string]bool{}
	for i, a := range in {
		if len(out) == maxPersonaItems {
			break
		}
		out = append(out, StashPersonaAddress{
			ID: itemID(a.ID, i, seen), Label: textcap.Line(a.Label, 80), Street: textcap.Line(a.Street, 200),
			PostalCode: textcap.Line(a.PostalCode, 20), City: textcap.Line(a.City, 100), Region: textcap.Line(a.Region, 100),
			Country: textcap.Line(a.Country, 100), Sensitive: a.Sensitive,
		})
	}
	return out
}

func cleanBirthday(s string) string {
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return ""
	}
	return s
}

func cleanPersona(p StashPersona) StashPersona {
	out := StashPersona{
		Name: textcap.Line(p.Name, 200), Emails: cleanItems(p.Emails), Phones: cleanItems(p.Phones),
		Addresses: cleanAddresses(p.Addresses), Birthday: cleanBirthday(p.Birthday), BirthdaySensitive: p.BirthdaySensitive,
		Extra: cleanItems(p.Extra), Pickups: cleanItems(p.Pickups),
	}
	for _, it := range out.Pickups {
		if it.ID == p.Preferred {
			out.Preferred = it.ID
		}
	}
	return out
}

func keepItems(next, old []StashPersonaItem) {
	for i, it := range next {
		if !it.Sensitive || it.Value != "" {
			continue
		}
		for _, o := range old {
			if o.ID == it.ID && o.Sensitive {
				next[i].Value = o.Value
			}
		}
	}
}

func emptyAddress(a StashPersonaAddress) bool {
	return a.Street == "" && a.PostalCode == "" && a.City == "" && a.Region == "" && a.Country == ""
}

func mergePersona(next StashPersona, old *StashPersona) StashPersona {
	if old == nil {
		return next
	}
	keepItems(next.Emails, old.Emails)
	keepItems(next.Phones, old.Phones)
	keepItems(next.Extra, old.Extra)
	keepItems(next.Pickups, old.Pickups)
	for i, a := range next.Addresses {
		if !a.Sensitive || !emptyAddress(a) {
			continue
		}
		for _, o := range old.Addresses {
			if o.ID == a.ID && o.Sensitive {
				o.Label = a.Label
				next.Addresses[i] = o
			}
		}
	}
	if next.BirthdaySensitive && next.Birthday == "" && old.BirthdaySensitive {
		next.Birthday = old.Birthday
	}
	return next
}

func blankItems(in []StashPersonaItem) []StashPersonaItem {
	out := make([]StashPersonaItem, len(in))
	for i, it := range in {
		if it.Sensitive {
			it.Value = ""
		}
		out[i] = it
	}
	return out
}

func blankPersona(p StashPersona) StashPersona {
	out := p
	out.Emails, out.Phones, out.Extra, out.Pickups = blankItems(p.Emails), blankItems(p.Phones), blankItems(p.Extra), blankItems(p.Pickups)
	out.Addresses = make([]StashPersonaAddress, len(p.Addresses))
	for i, a := range p.Addresses {
		if a.Sensitive {
			a = StashPersonaAddress{ID: a.ID, Label: a.Label, Sensitive: true}
		}
		out.Addresses[i] = a
	}
	if p.BirthdaySensitive {
		out.Birthday = ""
	}
	return out
}

func cardDigits(v string) (string, bool) {
	var b strings.Builder
	for _, r := range v {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-':
		default:
			return "", false
		}
	}
	d := b.String()
	if len(d) < 12 || len(d) > 19 || !luhn(d) {
		return "", false
	}
	return d, true
}

func luhn(d string) bool {
	sum := 0
	for i := range len(d) {
		n := int(d[len(d)-1-i] - '0')
		if i%2 == 1 {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
	}
	return sum%10 == 0
}

func cardBrand(d string) string {
	two, _ := strconv.Atoi(d[:2])
	four, _ := strconv.Atoi(d[:4])
	switch {
	case d[0] == '4':
		return "Visa"
	case (two >= 51 && two <= 55) || (four >= 2221 && four <= 2720):
		return "Mastercard"
	case two == 34 || two == 37:
		return "American Express"
	case four >= 2200 && four <= 2204:
		return "Mir"
	case two == 35:
		return "JCB"
	case two == 62:
		return "UnionPay"
	case four == 6011 || two == 65:
		return "Discover"
	}
	return ""
}
