package deviceapi

import (
	"context"
	"slices"
	"time"
)

const (
	FeatureProfiles  = "profiles"
	FeatureAppFreeze = "appFreeze"
	FeatureAppClose  = "appClose"
)

const profilePoll = 200 * time.Millisecond

type Process struct {
	Process    string   `json:"process"`
	PID        int      `json:"pid"`
	UID        int      `json:"uid"`
	Packages   []string `json:"packages"`
	Importance int      `json:"importance"`
	Frozen     bool     `json:"frozen,omitempty"`
}

func (c *Client) appCall(ctx context.Context, method, pkg string) error {
	if !ValidPackage(pkg) {
		return ErrInvalid
	}
	return c.Call(ctx, method, map[string]string{"package": pkg}, nil)
}

func (c *Client) StopApp(ctx context.Context, pkg string) error {
	return c.appCall(ctx, "apps.stop", pkg)
}

func (c *Client) StopAppUser(ctx context.Context, pkg string, user int) error {
	return c.userCall(ctx, "apps.stop", pkg, user)
}

func (c *Client) userCall(ctx context.Context, method, pkg string, user int) error {
	if !ValidPackage(pkg) || !ValidProfileUser(user) {
		return ErrInvalid
	}
	p := map[string]any{"package": pkg}
	if user > 0 {
		p["user"] = user
	}
	return c.Call(ctx, method, p, nil)
}

func (c *Client) FreezeApp(ctx context.Context, pkg string, user int, frozen bool) ([]int, error) {
	if !ValidPackage(pkg) || !ValidProfileUser(user) {
		return nil, ErrInvalid
	}
	p := map[string]any{"package": pkg, "frozen": frozen}
	if user > 0 {
		p["user"] = user
	}
	var out struct {
		PIDs []int `json:"pids"`
	}
	err := c.Call(ctx, "apps.freeze", p, &out)
	return capSlice(out.PIDs, 256), err
}

// What keeps an app open against CloseApp.
const (
	KeptFront    = "front"
	KeptCall     = "call"
	KeptPlaying  = "playing"
	KeptService  = "service"
	KeptHome     = "home"
	KeptKeyboard = "keyboard"
)

var keptWords = []string{KeptFront, KeptCall, KeptPlaying, KeptService, KeptHome, KeptKeyboard}

const maxWatched = 64

// AppClosed is the answer to CloseApp: Closed says that no task of the app is left, Kept why the phone left it alone.
type AppClosed struct {
	Closed  bool   `json:"closed"`
	Tasks   int    `json:"tasks"`
	Running bool   `json:"running"`
	Kept    string `json:"kept"`
}

// CloseApp does what a swipe in the recent apps does, so messages and alarms still reach the app. One in front on a
// display of watched stays.
func (c *Client) CloseApp(ctx context.Context, pkg string, user int, watched []int) (AppClosed, error) {
	if !ValidPackage(pkg) || !ValidProfileUser(user) || len(watched) > maxWatched || slices.ContainsFunc(watched, func(d int) bool { return d < 0 }) {
		return AppClosed{}, ErrInvalid
	}
	p := map[string]any{"package": pkg}
	if user > 0 {
		p["user"] = user
	}
	if len(watched) > 0 {
		p["watched"] = watched
	}
	var out AppClosed
	if err := c.Call(ctx, "apps.close", p, &out); err != nil {
		return AppClosed{}, err
	}
	if out.Kept != "" && !slices.Contains(keptWords, out.Kept) {
		return AppClosed{}, ErrProtocol
	}
	return out, nil
}

// thaw lets a frozen app run again. An app that cannot be frozen needs nothing.
func (c *Client) thaw(ctx context.Context, pkg string, user int) {
	if c.Hello().Has(FeatureAppFreeze) {
		_, _ = c.FreezeApp(ctx, pkg, user, false)
	}
}

type AndroidProfile struct {
	User    int    `json:"user"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Running bool   `json:"running"`
	Created bool   `json:"created,omitempty"`
	Storage *bool  `json:"storage,omitempty" doc:"Whether the shared storage of a running profile is there"`
}

func (c *Client) Profiles(ctx context.Context) ([]AndroidProfile, error) {
	var out struct {
		Profiles []AndroidProfile `json:"profiles"`
	}
	err := c.Call(ctx, "profiles.list", nil, &out)
	return capSlice(out.Profiles, MaxProfileUser+1), err
}

func (c *Client) EnsureProfile(ctx context.Context, name string) (AndroidProfile, error) {
	p := map[string]any{}
	if name != "" {
		if len(name) > 64 {
			return AndroidProfile{}, ErrInvalid
		}
		p["name"] = name
	}
	var out AndroidProfile
	err := c.Call(ctx, "profiles.ensure", p, &out)
	return out, err
}

// RestartProfile stops a profile and starts it again once its apps are gone: started earlier it would only go on.
func (c *Client) RestartProfile(ctx context.Context, user int) (AndroidProfile, error) {
	var out AndroidProfile
	if user <= 0 || user > MaxProfileUser {
		return out, ErrInvalid
	}
	p := map[string]int{"user": user}
	if err := c.Call(ctx, "profiles.stop", p, nil); err != nil {
		return out, err
	}
	for {
		var left struct {
			Processes []Process `json:"processes"`
		}
		if err := c.Call(ctx, "apps.running", p, &left); err != nil {
			return out, err
		}
		if !slices.ContainsFunc(left.Processes, func(x Process) bool { return x.UID/100000 == user }) {
			break
		}
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(profilePoll):
		}
	}
	err := c.Call(ctx, "profiles.ensure", p, &out)
	return out, err
}

func (c *Client) RemoveProfile(ctx context.Context, user int) error {
	if user <= 0 || user > MaxProfileUser {
		return ErrInvalid
	}
	return c.Call(ctx, "profiles.remove", map[string]int{"user": user}, nil)
}

func (c *Client) InstallProfileApp(ctx context.Context, pkg string, user int) error {
	if !ValidPackage(pkg) || user <= 0 || user > MaxProfileUser {
		return ErrInvalid
	}
	return c.Call(ctx, "profiles.install", map[string]any{"package": pkg, "user": user}, nil)
}

func (c *Client) ClearAppData(ctx context.Context, pkg string, user int) error {
	return c.userCall(ctx, "apps.clearData", pkg, user)
}

func (c *Client) ClearAppCache(ctx context.Context, pkg string, user int) error {
	return c.userCall(ctx, "apps.clearCache", pkg, user)
}

func (c *Client) Running(ctx context.Context, pkg string) ([]Process, error) {
	p := map[string]string{}
	if pkg != "" {
		if !ValidPackage(pkg) {
			return nil, ErrInvalid
		}
		p["package"] = pkg
	}
	var out struct {
		Processes []Process `json:"processes"`
	}
	err := c.Call(ctx, "apps.running", p, &out)
	ps := capSlice(out.Processes, 2000)
	for i := range ps {
		ps[i].Packages = capSlice(ps[i].Packages, 64)
		if len(ps[i].Process) > 256 {
			ps[i].Process = ps[i].Process[:256]
		}
	}
	return ps, err
}
