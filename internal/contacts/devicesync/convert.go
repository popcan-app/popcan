package devicesync

import (
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/contacts"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	phoneTypes = []string{
		"home", "mobile", "work", "fax_work", "fax_home", "pager", "other", "callback", "car", "company_main", "isdn", "main",
		"other_fax", "radio", "telex", "tty_tdd", "work_mobile", "work_pager", "assistant", "mms",
	}
	emailTypes   = []string{"home", "work", "other", "mobile"}
	addressTypes = []string{"home", "work", "other"}
)

func labelOf(typ, label string) string {
	switch typ {
	case "custom":
		return label
	case "fax_work", "fax_home", "other_fax":
		return "fax"
	}
	return typ
}

func typeOf(label string, known []string) (string, string) {
	switch {
	case label == "":
		return "other", ""
	case label == "fax" && slices.Contains(known, "fax_home"):
		return "fax_home", ""
	case slices.Contains(known, label):
		return label, ""
	}
	return "custom", label
}

func fullName(n deviceapi.ContactName) string {
	if n.Display != "" {
		return n.Display
	}
	return strings.Join(strings.Fields(strings.Join([]string{n.Prefix, n.Given, n.Middle, n.Family, n.Suffix}, " ")), " ")
}

func FromDevice(c deviceapi.Contact) contacts.ContactInput {
	in := contacts.ContactInput{
		Name: textcap.Line(fullName(c.Name), 1000), Given: c.Name.Given, Family: c.Name.Family,
		Org: c.Organization.Company, Title: c.Organization.Title, Note: c.Note, Favorite: c.Starred,
	}
	for _, g := range c.Groups {
		if g == contacts.FavoritesGroup {
			in.Favorite = true
			continue
		}
		in.Labels = append(in.Labels, g)
	}
	for _, p := range c.Phones {
		in.Phones = append(in.Phones, contacts.ContactValue{Label: labelOf(p.Type, p.Label), Value: p.Number})
	}
	for _, e := range c.Emails {
		in.Emails = append(in.Emails, contacts.ContactValue{Label: labelOf(e.Type, e.Label), Value: e.Address})
	}
	for _, a := range c.Addresses {
		in.Addresses = append(in.Addresses, contacts.ContactValue{Label: labelOf(a.Type, a.Label), Value: a.Formatted})
	}
	if in.Name == "" {
		for _, v := range [][]contacts.ContactValue{in.Phones, in.Emails} {
			for _, x := range v {
				if s := textcap.Line(x.Value, 1000); s != "" && in.Name == "" {
					in.Name = s
				}
			}
		}
	}
	if in.Name == "" {
		in.Name = textcap.Line(in.Org, 1000)
	}
	return in
}

func ToDevice(it contacts.ContactItem, groups bool) deviceapi.Contact {
	c := deviceapi.Contact{
		ID: it.ID, Version: strconv.FormatInt(it.Version, 10), Starred: it.Favorite,
		Name:         deviceapi.ContactName{Display: it.Name, Given: it.Given, Family: it.Family},
		Organization: deviceapi.ContactOrganization{Company: it.Org, Title: it.Title}, Note: it.Note,
		Phones: []deviceapi.ContactPhone{}, Emails: []deviceapi.ContactEmail{}, Addresses: []deviceapi.ContactAddress{},
	}
	for _, p := range it.Phones {
		t, l := typeOf(p.Label, phoneTypes)
		c.Phones = append(c.Phones, deviceapi.ContactPhone{Number: p.Value, Type: t, Label: l})
	}
	for _, e := range it.Emails {
		t, l := typeOf(e.Label, emailTypes)
		c.Emails = append(c.Emails, deviceapi.ContactEmail{Address: e.Value, Type: t, Label: l})
	}
	for _, a := range it.Addresses {
		t, l := typeOf(a.Label, addressTypes)
		c.Addresses = append(c.Addresses, deviceapi.ContactAddress{Formatted: a.Value, Type: t, Label: l})
	}
	if groups {
		c.Groups = []string{}
		limit := deviceapi.MaxContactList
		if it.Favorite {
			limit--
		}
		for _, g := range it.Labels {
			if g != contacts.FavoritesGroup && len(g) <= 256 && len(c.Groups) < limit {
				c.Groups = append(c.Groups, g)
			}
		}
		if it.Favorite {
			c.Groups = append(c.Groups, contacts.FavoritesGroup)
		}
	}
	return c
}

func changeOf(ch deviceapi.ContactChange, groups bool) contacts.DeviceChange {
	out := contacts.DeviceChange{
		LocalID: string(ch.LocalID), LocalVersion: string(ch.LocalVersion), ID: ch.ID, Version: ch.Version, Deleted: ch.Deleted, HasGroups: groups,
	}
	if ch.Contact != nil {
		out.Contact = FromDevice(*ch.Contact)
	}
	return out
}
