package deviceapi

import "context"

const (
	FeatureProfiles  = "profiles"
	FeatureAppFreeze = "appFreeze"
)

type Process struct {
	Process    string   `json:"process"`
	PID        int      `json:"pid"`
	UID        int      `json:"uid"`
	Packages   []string `json:"packages"`
	Importance int      `json:"importance"`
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
	if !ValidPackage(pkg) || !ValidProfileUser(user) {
		return ErrInvalid
	}
	p := map[string]any{"package": pkg}
	if user > 0 {
		p["user"] = user
	}
	return c.Call(ctx, "apps.stop", p, nil)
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

type AndroidProfile struct {
	User    int    `json:"user"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Running bool   `json:"running"`
	Created bool   `json:"created,omitempty"`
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

func (c *Client) ClearAppData(ctx context.Context, pkg string) error {
	return c.appCall(ctx, "apps.clearData", pkg)
}

func (c *Client) ClearAppCache(ctx context.Context, pkg string) error {
	return c.appCall(ctx, "apps.clearCache", pkg)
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

func RunningPackages(ps []Process) map[string]bool {
	out := map[string]bool{}
	for _, p := range ps {
		for _, pkg := range p.Packages {
			if ValidPackage(pkg) {
				out[pkg] = true
			}
		}
	}
	return out
}
