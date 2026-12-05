package deviceapi

import (
	"context"
	"encoding/json"
	"slices"
)

const (
	EventNetUIDs   = "net.uids"
	MaxNetUIDs     = 4096
	MaxUIDPackages = 64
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

func appUID(u int) bool { return u >= 10000 && u <= 19999 }

func cleanUIDs(in []NetUID) []NetUID {
	out := []NetUID{}
	uids := map[int]bool{}
	pkgs := map[string]bool{}
	for _, u := range in {
		if len(out) >= MaxNetUIDs {
			break
		}
		if !appUID(u.UID) || uids[u.UID] {
			continue
		}
		c := NetUID{UID: u.UID, Packages: []string{}}
		if len(u.SharedUserID) <= 255 && packageName.MatchString(u.SharedUserID) {
			c.SharedUserID = u.SharedUserID
		}
		for _, p := range u.Packages {
			if len(c.Packages) >= MaxUIDPackages {
				break
			}
			if ValidPackage(p) && !pkgs[p] {
				pkgs[p] = true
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
