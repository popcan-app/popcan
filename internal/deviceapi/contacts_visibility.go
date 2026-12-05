package deviceapi

import (
	"context"
	"unicode/utf8"
)

const (
	maxVisibilityContacts = 10000
	maxVisibilityGroups   = 500
	maxVisibilityApps     = 4096
)

type ContactsVisibility struct {
	Package   string   `json:"package"`
	Mode      string   `json:"mode"`
	Contacts  []string `json:"contacts,omitempty"`
	Groups    []string `json:"groups,omitempty"`
	Installed bool     `json:"installed"`
	Visible   *int     `json:"visible,omitempty"`
	Created   *int     `json:"created,omitempty"`
	Forget    bool     `json:"-"`
}

type ContactsVisibilityList struct {
	Apps  []ContactsVisibility `json:"apps"`
	Ready bool                 `json:"ready"`
}

func validLabels(xs []string, limit int) bool {
	if len(xs) > limit {
		return false
	}
	for _, x := range xs {
		if x == "" || len(x) > 256 || !utf8.ValidString(x) {
			return false
		}
	}
	return true
}

func (c *Client) ContactsVisibilitySet(ctx context.Context, v ContactsVisibility) (ContactsVisibility, error) {
	ok := ValidPackage(v.Package) && validLabels(v.Contacts, maxVisibilityContacts) && validLabels(v.Groups, maxVisibilityGroups)
	switch v.Mode {
	case "all", "none":
		ok = ok && len(v.Contacts) == 0 && len(v.Groups) == 0
	case "some":
	default:
		ok = false
	}
	if !ok {
		return ContactsVisibility{}, ErrInvalid
	}
	req := map[string]any{"package": v.Package, "mode": v.Mode}
	if v.Mode == "some" {
		req["contacts"], req["groups"] = nonNil(v.Contacts), nonNil(v.Groups)
	}
	if v.Forget {
		req["forgetCreated"] = true
	}
	var out ContactsVisibility
	if err := c.Call(ctx, "contacts.visibility.set", req, &out); err != nil {
		return ContactsVisibility{}, err
	}
	return capVisibility(out), nil
}

func (c *Client) ContactsVisibilityList(ctx context.Context) (ContactsVisibilityList, error) {
	var out ContactsVisibilityList
	if err := c.Call(ctx, "contacts.visibility.list", nil, &out); err != nil {
		return ContactsVisibilityList{}, err
	}
	if len(out.Apps) > maxVisibilityApps {
		out.Apps = out.Apps[:maxVisibilityApps]
	}
	for i := range out.Apps {
		out.Apps[i] = capVisibility(out.Apps[i])
	}
	return out, nil
}

func nonNil(xs []string) []string {
	if xs == nil {
		return []string{}
	}
	return xs
}

func capVisibility(v ContactsVisibility) ContactsVisibility {
	if len(v.Contacts) > maxVisibilityContacts {
		v.Contacts = v.Contacts[:maxVisibilityContacts]
	}
	if len(v.Groups) > maxVisibilityGroups {
		v.Groups = v.Groups[:maxVisibilityGroups]
	}
	if !ValidPackage(v.Package) {
		v.Package = ""
	}
	if v.Visible != nil && *v.Visible < 0 {
		v.Visible = nil
	}
	if v.Created != nil && *v.Created < 0 {
		v.Created = nil
	}
	return v
}
