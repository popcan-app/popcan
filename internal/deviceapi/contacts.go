package deviceapi

import (
	"context"
	"encoding/json"
	"strconv"
	"unicode/utf8"
)

const (
	MaxContactsBatch  = 500
	MaxContactString  = 16 << 10
	MaxContactList    = 50
	maxContactID      = 256
	maxRef            = 64
	maxCreatedBy      = 16
	maxContactsListed = 1 << 20
)

type Ref string

func ValidRef(r Ref) bool {
	if r == "" || len(r) > maxRef {
		return false
	}
	if len(r) > 2 && r[:2] == "s:" {
		r = r[2:]
	} else if _, err := strconv.ParseUint(string(r), 10, 63); err != nil {
		return false
	}
	for _, c := range []byte(r) {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '_' && c != '-' && c != '.' && c != ':' {
			return false
		}
	}
	return true
}

func (r *Ref) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] >= '0' && b[0] <= '9' {
		if v, err := strconv.ParseUint(string(b), 10, 63); err == nil {
			*r = Ref(strconv.FormatUint(v, 10))
			return nil
		}
	}
	var s string
	if json.Unmarshal(b, &s) == nil && s != "" && ValidRef(Ref("s:"+s)) {
		*r = Ref("s:" + s)
		return nil
	}
	*r = ""
	return nil
}

func (r Ref) MarshalJSON() ([]byte, error) {
	s := string(r)
	if len(s) > 2 && s[:2] == "s:" {
		return json.Marshal(s[2:])
	}
	if _, err := strconv.ParseUint(s, 10, 63); err == nil {
		return []byte(s), nil
	}
	return nil, ErrInvalid
}

type ContactName struct {
	Display string `json:"display"`
	Given   string `json:"given"`
	Family  string `json:"family"`
	Middle  string `json:"middle"`
	Prefix  string `json:"prefix"`
	Suffix  string `json:"suffix"`
}

type ContactPhone struct {
	Number string `json:"number"`
	Type   string `json:"type,omitempty"`
	Label  string `json:"label,omitempty"`
}

type ContactEmail struct {
	Address string `json:"address"`
	Type    string `json:"type,omitempty"`
	Label   string `json:"label,omitempty"`
}

type ContactAddress struct {
	Formatted string `json:"formatted"`
	Type      string `json:"type,omitempty"`
	Label     string `json:"label,omitempty"`
}

type ContactOrganization struct {
	Company string `json:"company"`
	Title   string `json:"title"`
}

type Contact struct {
	ID           string              `json:"id,omitempty"`
	Version      string              `json:"version,omitempty"`
	Deleted      bool                `json:"deleted,omitempty"`
	Starred      bool                `json:"starred"`
	Name         ContactName         `json:"name"`
	Phones       []ContactPhone      `json:"phones"`
	Emails       []ContactEmail      `json:"emails"`
	Addresses    []ContactAddress    `json:"addresses"`
	Organization ContactOrganization `json:"organization"`
	Note         string              `json:"note"`
	Groups       []string            `json:"groups,omitempty"`
}

type ContactChange struct {
	LocalID      Ref      `json:"localId"`
	ID           string   `json:"id,omitempty"`
	Version      string   `json:"version,omitempty"`
	LocalVersion Ref      `json:"localVersion"`
	Deleted      bool     `json:"deleted"`
	CreatedBy    []string `json:"createdBy,omitempty"`
	Contact      *Contact `json:"contact,omitempty"`
}

type ContactsPullResult struct {
	Changes []ContactChange `json:"changes"`
	More    bool            `json:"more"`
	Skipped int             `json:"-"`
}

type ContactPushed struct {
	ID      string `json:"id"`
	LocalID Ref    `json:"localId,omitempty"`
	Deleted bool   `json:"deleted,omitempty"`
}

type ContactsPushResult struct {
	Upserted int             `json:"upserted"`
	Deleted  int             `json:"deleted"`
	Items    []ContactPushed `json:"items"`
}

type ContactAck struct {
	LocalID      Ref    `json:"localId"`
	LocalVersion Ref    `json:"localVersion"`
	ID           string `json:"id,omitempty"`
	Version      string `json:"version,omitempty"`
}

type ContactsAckResult struct {
	Acked int   `json:"acked"`
	Stale []Ref `json:"stale"`
}

type ListedContact struct {
	LocalID Ref      `json:"localId"`
	ID      string   `json:"id,omitempty"`
	Version string   `json:"version,omitempty"`
	Contact *Contact `json:"contact,omitempty"`
}

type ContactsListResult struct {
	Contacts []ListedContact `json:"contacts"`
	Total    int             `json:"total"`
}

func ValidContactID(id string) bool {
	return id != "" && len(id) <= maxContactID && utf8.ValidString(id)
}

func validString(s string) bool { return len(s) <= MaxContactString && utf8.ValidString(s) }

func validContact(c Contact) bool {
	if !ValidContactID(c.ID) || !validString(c.Version) {
		return false
	}
	if c.Deleted {
		return true
	}
	n := c.Name
	ok := validString(n.Display) && validString(n.Given) && validString(n.Family) && validString(n.Middle) && validString(n.Prefix) && validString(n.Suffix) &&
		validString(c.Organization.Company) && validString(c.Organization.Title) && validString(c.Note) &&
		len(c.Phones) <= MaxContactList && len(c.Emails) <= MaxContactList && len(c.Addresses) <= MaxContactList &&
		validLabels(c.Groups, MaxContactList)
	for _, p := range c.Phones {
		ok = ok && validString(p.Number) && validString(p.Type) && validString(p.Label)
	}
	for _, e := range c.Emails {
		ok = ok && validString(e.Address) && validString(e.Type) && validString(e.Label)
	}
	for _, a := range c.Addresses {
		ok = ok && validString(a.Formatted) && validString(a.Type) && validString(a.Label)
	}
	return ok
}

func pushBody(c Contact) any {
	if c.Deleted {
		return map[string]any{"id": c.ID, "deleted": true}
	}
	c.Phones, c.Emails, c.Addresses, c.Groups = nonNilSlice(c.Phones), nonNilSlice(c.Emails), nonNilSlice(c.Addresses), nonNil(c.Groups)
	return c
}

func nonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func (c *Client) ContactsPush(ctx context.Context, contacts []Contact) (ContactsPushResult, error) {
	if len(contacts) == 0 || len(contacts) > MaxContactsBatch {
		return ContactsPushResult{Items: []ContactPushed{}}, ErrInvalid
	}
	body := make([]any, 0, len(contacts))
	for _, x := range contacts {
		if !validContact(x) {
			return ContactsPushResult{Items: []ContactPushed{}}, ErrInvalid
		}
		body = append(body, pushBody(x))
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "contacts.push", map[string]any{"contacts": body}, &raw); err != nil {
		return ContactsPushResult{Items: []ContactPushed{}}, err
	}
	return DecodeContactsPush(raw)
}

func (c *Client) ContactsPull(ctx context.Context, limit int) (ContactsPullResult, error) {
	if limit < 1 || limit > MaxContactsBatch {
		return ContactsPullResult{Changes: []ContactChange{}}, ErrInvalid
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "contacts.pull", map[string]int{"limit": limit}, &raw); err != nil {
		return ContactsPullResult{Changes: []ContactChange{}}, err
	}
	return DecodeContactsPull(raw, limit)
}

func (c *Client) ContactsAck(ctx context.Context, items []ContactAck) (ContactsAckResult, error) {
	if len(items) == 0 || len(items) > MaxContactsBatch {
		return ContactsAckResult{Stale: []Ref{}}, ErrInvalid
	}
	for _, a := range items {
		if !ValidRef(a.LocalID) || !ValidRef(a.LocalVersion) || (a.ID != "" && !ValidContactID(a.ID)) || !validString(a.Version) {
			return ContactsAckResult{Stale: []Ref{}}, ErrInvalid
		}
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "contacts.ack", map[string]any{"items": items}, &raw); err != nil {
		return ContactsAckResult{Stale: []Ref{}}, err
	}
	return DecodeContactsAck(raw, len(items))
}

func (c *Client) ContactsList(ctx context.Context, offset, limit int) (ContactsListResult, error) {
	if offset < 0 || offset > maxContactsListed || limit < 1 || limit > MaxContactsBatch {
		return ContactsListResult{Contacts: []ListedContact{}}, ErrInvalid
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "contacts.list", map[string]int{"offset": offset, "limit": limit}, &raw); err != nil {
		return ContactsListResult{Contacts: []ListedContact{}}, err
	}
	return DecodeContactsList(raw, limit)
}

func (c *Client) ContactsReset(ctx context.Context) (int, error) {
	var out struct {
		Deleted int `json:"deleted"`
	}
	if err := c.Call(ctx, "contacts.reset", nil, &out); err != nil {
		return 0, err
	}
	return max(out.Deleted, 0), nil
}

func capString(s string) string { return truncate(s, MaxContactString) }

func sanitizeContact(c *Contact) *Contact {
	if c == nil {
		return nil
	}
	out := *c
	if !ValidContactID(out.ID) {
		out.ID = ""
	}
	out.Version = truncate(out.Version, maxContactID)
	out.Name = ContactName{
		Display: capString(c.Name.Display), Given: capString(c.Name.Given), Family: capString(c.Name.Family),
		Middle: capString(c.Name.Middle), Prefix: capString(c.Name.Prefix), Suffix: capString(c.Name.Suffix),
	}
	out.Organization = ContactOrganization{Company: capString(c.Organization.Company), Title: capString(c.Organization.Title)}
	out.Note = capString(c.Note)
	out.Phones = capSlice(c.Phones, MaxContactList)
	for i, p := range out.Phones {
		out.Phones[i] = ContactPhone{Number: capString(p.Number), Type: truncate(p.Type, 32), Label: capString(p.Label)}
	}
	out.Emails = capSlice(c.Emails, MaxContactList)
	for i, e := range out.Emails {
		out.Emails[i] = ContactEmail{Address: capString(e.Address), Type: truncate(e.Type, 32), Label: capString(e.Label)}
	}
	out.Addresses = capSlice(c.Addresses, MaxContactList)
	for i, a := range out.Addresses {
		out.Addresses[i] = ContactAddress{Formatted: capString(a.Formatted), Type: truncate(a.Type, 32), Label: capString(a.Label)}
	}
	groups := make([]string, 0, min(len(c.Groups), MaxContactList))
	for _, g := range c.Groups {
		if len(groups) == MaxContactList {
			break
		}
		if g != "" && len(g) <= 256 && utf8.ValidString(g) {
			groups = append(groups, g)
		}
	}
	out.Groups = groups
	return &out
}

func DecodeContactsPull(raw []byte, limit int) (ContactsPullResult, error) {
	var out ContactsPullResult
	if len(raw) > DefaultMaxLine || json.Unmarshal(raw, &out) != nil {
		return ContactsPullResult{Changes: []ContactChange{}}, ErrProtocol
	}
	limit = min(max(limit, 1), MaxContactsBatch)
	keep := make([]ContactChange, 0, min(len(out.Changes), limit))
	seen := map[Ref]bool{}
	for _, ch := range out.Changes {
		if len(keep) == limit {
			out.Skipped++
			continue
		}
		if !ValidRef(ch.LocalID) || !ValidRef(ch.LocalVersion) || seen[ch.LocalID] || (!ch.Deleted && ch.Contact == nil) {
			out.Skipped++
			continue
		}
		seen[ch.LocalID] = true
		if !ValidContactID(ch.ID) {
			ch.ID = ""
		}
		ch.Version = truncate(ch.Version, maxContactID)
		created := make([]string, 0, min(len(ch.CreatedBy), maxCreatedBy))
		for _, p := range ch.CreatedBy {
			if ValidPackage(p) && len(created) < maxCreatedBy {
				created = append(created, p)
			}
		}
		ch.CreatedBy = created
		ch.Contact = sanitizeContact(ch.Contact)
		keep = append(keep, ch)
	}
	out.Changes = keep
	return out, nil
}

func DecodeContactsPush(raw []byte) (ContactsPushResult, error) {
	var out ContactsPushResult
	if len(raw) > DefaultMaxLine || json.Unmarshal(raw, &out) != nil {
		return ContactsPushResult{Items: []ContactPushed{}}, ErrProtocol
	}
	keep := make([]ContactPushed, 0, min(len(out.Items), MaxContactsBatch))
	for _, it := range out.Items {
		if len(keep) == MaxContactsBatch {
			break
		}
		if !ValidContactID(it.ID) || (!it.Deleted && !ValidRef(it.LocalID)) {
			continue
		}
		keep = append(keep, it)
	}
	out.Items = keep
	out.Upserted, out.Deleted = min(max(out.Upserted, 0), MaxContactsBatch), min(max(out.Deleted, 0), MaxContactsBatch)
	return out, nil
}

func DecodeContactsAck(raw []byte, sent int) (ContactsAckResult, error) {
	var out ContactsAckResult
	if len(raw) > DefaultMaxLine || json.Unmarshal(raw, &out) != nil {
		return ContactsAckResult{Stale: []Ref{}}, ErrProtocol
	}
	sent = min(max(sent, 0), MaxContactsBatch)
	stale := make([]Ref, 0, min(len(out.Stale), sent))
	for _, r := range out.Stale {
		if ValidRef(r) && len(stale) < sent {
			stale = append(stale, r)
		}
	}
	out.Stale = stale
	out.Acked = min(max(out.Acked, 0), sent)
	return out, nil
}

func DecodeContactsList(raw []byte, limit int) (ContactsListResult, error) {
	var out ContactsListResult
	if len(raw) > DefaultMaxLine || json.Unmarshal(raw, &out) != nil {
		return ContactsListResult{Contacts: []ListedContact{}}, ErrProtocol
	}
	limit = min(max(limit, 1), MaxContactsBatch)
	keep := make([]ListedContact, 0, min(len(out.Contacts), limit))
	for _, c := range out.Contacts {
		if len(keep) == limit {
			break
		}
		if !ValidRef(c.LocalID) {
			continue
		}
		if !ValidContactID(c.ID) {
			c.ID = ""
		}
		c.Version = truncate(c.Version, maxContactID)
		c.Contact = sanitizeContact(c.Contact)
		keep = append(keep, c)
	}
	out.Contacts = keep
	out.Total = min(max(out.Total, 0), maxContactsListed)
	return out, nil
}
