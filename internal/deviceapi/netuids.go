package deviceapi

import (
	"cmp"
	"context"
	"encoding/json"
	"net/netip"
	"slices"
)

const (
	EventNetUIDs    = "net.uids"
	EventNetChanged = "net.changed"
	EventNetHelper  = "net.helper"
	MaxNetUIDs      = 4096
	MaxUIDPackages  = 64
	MaxSubnets      = 64
)

type NetUID struct {
	UID          int      `json:"uid"`
	Packages     []string `json:"packages"`
	SharedUserID string   `json:"sharedUserId,omitempty"`
}

type NetUIDsEvent struct {
	Added   []NetUID `json:"added"`
	Removed []int    `json:"removed"`
}

type NetAvailable struct {
	Redirect bool `json:"redirect"`
	TProxy   bool `json:"tproxy"`
	IPv6     bool `json:"ipv6"`
	DNS      bool `json:"dns"`
}

func appUID(u int) bool {
	if u < 0 {
		return false
	}
	app := u % 100000
	user := u / 100000
	return user <= MaxProfileUser && app >= 10000 && app <= 29999
}

type userPkg struct {
	user int
	pkg  string
}

func cleanUIDs(in []NetUID) []NetUID {
	out := []NetUID{}
	uids := map[int]bool{}
	pkgs := map[userPkg]bool{}
	for _, u := range in {
		if len(out) >= MaxNetUIDs {
			break
		}
		if !appUID(u.UID) || uids[u.UID] {
			continue
		}
		user := u.UID / 100000
		c := NetUID{UID: u.UID, Packages: []string{}}
		if len(u.SharedUserID) <= 255 && sharedUserID.MatchString(u.SharedUserID) {
			c.SharedUserID = u.SharedUserID
		}
		for _, p := range u.Packages {
			if len(c.Packages) >= MaxUIDPackages {
				break
			}
			k := userPkg{user, p}
			if ValidPackage(p) && !pkgs[k] {
				pkgs[k] = true
				c.Packages = append(c.Packages, p)
			}
		}
		if len(c.Packages) == 0 {
			continue
		}
		slices.Sort(c.Packages)
		uids[u.UID] = true
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b NetUID) int { return a.UID - b.UID })
	return out
}

func DecodeNetUIDs(b []byte) ([]NetUID, error) {
	var w struct {
		UIDs []NetUID `json:"uids"`
	}
	if len(b) > DefaultMaxLine || json.Unmarshal(b, &w) != nil {
		return nil, ErrProtocol
	}
	return cleanUIDs(w.UIDs), nil
}

func DecodeNetUIDsEvent(b []byte) (NetUIDsEvent, error) {
	var w NetUIDsEvent
	if len(b) > DefaultMaxLine || json.Unmarshal(b, &w) != nil {
		return NetUIDsEvent{}, ErrProtocol
	}
	out := NetUIDsEvent{Added: cleanUIDs(w.Added), Removed: []int{}}
	seen := map[int]bool{}
	for _, u := range w.Removed {
		if len(out.Removed) >= MaxNetUIDs {
			break
		}
		if appUID(u) && !seen[u] {
			seen[u] = true
			out.Removed = append(out.Removed, u)
		}
	}
	slices.Sort(out.Removed)
	return out, nil
}

func DecodeNetAvailable(b []byte) (NetAvailable, error) {
	var w struct {
		Available NetAvailable `json:"available"`
	}
	if len(b) > DefaultMaxLine || json.Unmarshal(b, &w) != nil {
		return NetAvailable{}, ErrProtocol
	}
	return w.Available, nil
}

type IsolationState struct {
	Subnets []netip.Prefix
	Extra   []netip.Prefix
}

func DecodeIsolationSubnets(b []byte) ([]netip.Prefix, error) {
	st, err := DecodeIsolation(b)
	return st.Subnets, err
}

func DecodeIsolation(b []byte) (IsolationState, error) {
	var w struct {
		Subnets      []string `json:"subnets"`
		ExtraSubnets []string `json:"extraSubnets"`
	}
	if len(b) > DefaultMaxLine || json.Unmarshal(b, &w) != nil {
		return IsolationState{}, ErrProtocol
	}
	return IsolationState{Subnets: prefixList(w.Subnets), Extra: prefixList(w.ExtraSubnets)}, nil
}

func prefixList(in []string) []netip.Prefix {
	out := []netip.Prefix{}
	for _, s := range in {
		if len(out) >= MaxSubnets {
			break
		}
		if len(s) > 64 {
			continue
		}
		p, err := netip.ParsePrefix(s)
		if err != nil {
			continue
		}
		out = append(out, p.Masked())
	}
	slices.SortFunc(out, func(a, b netip.Prefix) int {
		return cmp.Or(a.Addr().Compare(b.Addr()), cmp.Compare(a.Bits(), b.Bits()))
	})
	return slices.Compact(out)
}

func DecodeNetHelper(b []byte) (bool, error) {
	var w struct {
		Connected bool `json:"connected"`
	}
	if len(b) > DefaultMaxLine || json.Unmarshal(b, &w) != nil {
		return false, ErrProtocol
	}
	return w.Connected, nil
}

func (c *Client) NetIsolationSubnets(ctx context.Context) ([]netip.Prefix, error) {
	st, err := c.NetIsolation(ctx)
	return st.Subnets, err
}

func (c *Client) NetIsolation(ctx context.Context) (IsolationState, error) {
	var raw json.RawMessage
	if err := c.Call(ctx, "net.isolation.state", nil, &raw); err != nil {
		return IsolationState{}, err
	}
	return DecodeIsolation(raw)
}

func (c *Client) NetUIDs(ctx context.Context) ([]NetUID, error) {
	var raw json.RawMessage
	if err := c.Call(ctx, "net.uids", nil, &raw); err != nil {
		return nil, err
	}
	return DecodeNetUIDs(raw)
}

func (c *Client) NetAvailable(ctx context.Context) (NetAvailable, error) {
	var raw json.RawMessage
	if err := c.Call(ctx, "net.state", nil, &raw); err != nil {
		return NetAvailable{}, err
	}
	return DecodeNetAvailable(raw)
}

func (c *Client) NetDefaultSet(ctx context.Context, route string, mitm bool) (NetState, error) {
	if route != "direct" && !routeID.MatchString(route) {
		return NetState{}, ErrInvalid
	}
	var out NetState
	err := c.Call(ctx, "net.default.set", map[string]any{"route": route, "mitm": mitm}, &out)
	return out, err
}
