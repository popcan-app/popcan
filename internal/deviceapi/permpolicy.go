package deviceapi

import (
	"context"
	"slices"
	"strconv"
)

const (
	FeaturePermissionPolicy    = "permissionPolicy"
	EventPermissionsReconciled = "permissions.reconciled"
	PolicyAll                  = "all"
	PolicyOff                  = "off"
	maxPolicyApps              = 2000
	maxPolicyVersion           = 256
)

var PermissionSpecials = []string{"exactAlarm", "noHibernation", "battery"}

type PermissionPolicy struct {
	Version string                       `json:"version"`
	Mode    string                       `json:"mode"`
	Special []string                     `json:"special"`
	Exclude []string                     `json:"exclude"`
	Apps    map[string]map[string]string `json:"apps"`
	Access  map[string]AccessChoice      `json:"access"`
	// Users are the choices for the copies in profiles, by user. Once it is there, even empty, the choices above are the
	// main app's alone. Nil leaves it out, for images without FeatureAppUsers.
	Users map[string]PolicyChoices `json:"users,omitzero"`
}

type PolicyChoices struct {
	Apps   map[string]map[string]string `json:"apps"`
	Access map[string]AccessChoice      `json:"access"`
}

func validChoices(apps map[string]map[string]string, access map[string]AccessChoice) bool {
	if len(apps) > maxPolicyApps || len(access) > maxPolicyApps {
		return false
	}
	for pkg, m := range apps {
		if !ValidPackage(pkg) {
			return false
		}
		for g, lv := range m {
			if !slices.Contains(PermissionGroups, g) || !slices.Contains(PermissionLevels, lv) {
				return false
			}
		}
	}
	for pkg, a := range access {
		if !ValidPackage(pkg) || a.Battery != "" && !slices.Contains(BatteryModes, a.Battery) {
			return false
		}
	}
	return true
}

type AccessChoice struct {
	ExactAlarm  *bool  `json:"exactAlarm,omitempty"`
	Hibernation *bool  `json:"hibernation,omitempty"`
	FullScreen  *bool  `json:"fullScreen,omitempty"`
	AllFiles    *bool  `json:"allFiles,omitempty"`
	Battery     string `json:"battery,omitempty"`
}

func (a AccessChoice) Empty() bool {
	return a.ExactAlarm == nil && a.Hibernation == nil && a.FullScreen == nil && a.AllFiles == nil && a.Battery == ""
}

func (p PermissionPolicy) Valid() bool {
	if len(p.Version) > maxPolicyVersion || p.Mode != PolicyAll && p.Mode != PolicyOff {
		return false
	}
	for _, x := range p.Special {
		if !slices.Contains(PermissionSpecials, x) {
			return false
		}
	}
	for _, g := range p.Exclude {
		if !slices.Contains(PermissionGroups, g) {
			return false
		}
	}
	for user, c := range p.Users {
		if u, err := strconv.Atoi(user); err != nil || u < 1 || !ValidProfileUser(u) || strconv.Itoa(u) != user || !validChoices(c.Apps, c.Access) {
			return false
		}
	}
	return validChoices(p.Apps, p.Access)
}

func (c *Client) PermissionPolicyVersion(ctx context.Context) (string, error) {
	var out struct {
		Version string `json:"version"`
	}
	if err := c.Call(ctx, "permissions.policy.get", map[string]any{}, &out); err != nil {
		return "", err
	}
	if len(out.Version) > maxPolicyVersion {
		return "", ErrProtocol
	}
	return out.Version, nil
}

func (c *Client) SetPermissionPolicy(ctx context.Context, p PermissionPolicy) (string, error) {
	if !p.Valid() {
		return "", ErrInvalid
	}
	if p.Special == nil {
		p.Special = []string{}
	}
	if p.Exclude == nil {
		p.Exclude = []string{}
	}
	if p.Apps == nil {
		p.Apps = map[string]map[string]string{}
	}
	if p.Access == nil {
		p.Access = map[string]AccessChoice{}
	}
	var out struct {
		Version string `json:"version"`
	}
	if err := c.Call(ctx, "permissions.policy.set", p, &out); err != nil {
		return "", err
	}
	if out.Version != p.Version {
		return "", ErrProtocol
	}
	return out.Version, nil
}
