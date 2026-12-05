package deviceapi

import "context"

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
