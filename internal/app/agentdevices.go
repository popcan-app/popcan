package app

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/slots"
)

var agentKeys = map[string]int{
	"back": 4, "home": 3, "enter": 66, "delete": 67, "tab": 61, "escape": 111,
	"recents": 187, "power": 26, "volumeUp": 24, "volumeDown": 25,
	"up": 19, "down": 20, "left": 21, "right": 22, "menu": 82, "search": 84,
}

type appGate interface {
	AgentsAllowed(ctx context.Context, device, pkg string) (bool, error)
	Blocked(ctx context.Context, device string) (map[string]bool, error)
}

type agentDevices struct {
	m      *fleet.Manager
	slots  *slots.Manager
	policy appGate
}

func (d agentDevices) guarded(ctx context.Context, id string, display *int, f func(*deviceapi.Client) error) error {
	if d.policy == nil {
		return d.do(ctx, id, f)
	}
	blocked, err := d.policy.Blocked(ctx, id)
	if err != nil {
		return agenttools.ErrDenied
	}
	return d.do(ctx, id, func(c *deviceapi.Client) error {
		if len(blocked) > 0 {
			tasks, err := c.Tasks(ctx, display)
			if err != nil {
				return agenttools.ErrDenied
			}
			for _, t := range tasks {
				if t.Top && blocked[t.Package] {
					return agenttools.ErrDenied
				}
			}
		}
		return f(c)
	})
}

func mapDeviceErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, agenttools.ErrUnsupported), errors.Is(err, agenttools.ErrInvalid), errors.Is(err, agenttools.ErrDenied):
		return err
	case errors.Is(err, deviceapi.ErrInvalid):
		return agenttools.ErrInvalid
	case errors.Is(err, devices.ErrNotFound):
		return agenttools.ErrNotFound
	case deviceapi.Code(err) == "not_found":
		return agenttools.ErrNotFound
	case deviceapi.Code(err) == "invalid_params":
		return agenttools.ErrInvalid
	}
	return errors.Join(agenttools.ErrUnavailable, err)
}

func (d agentDevices) do(ctx context.Context, id string, f func(*deviceapi.Client) error) error {
	return mapDeviceErr(d.m.Do(ctx, id, f))
}

func (d agentDevices) List(ctx context.Context) ([]agenttools.Device, error) {
	list, err := d.m.List(ctx)
	if err != nil {
		return nil, mapDeviceErr(err)
	}
	out := make([]agenttools.Device, 0, len(list))
	for _, x := range list {
		dev := agenttools.Device{ID: x.ID, Name: x.Name, State: string(x.State), Displays: []agenttools.Display{}}
		if x.Connected {
			holders := map[int]string{}
			if d.slots != nil {
				for _, l := range d.slots.Snapshot(x.ID).Leases {
					holders[l.Display] = l.Holder.Name
				}
			}
			_ = d.m.Do(ctx, x.ID, func(c *deviceapi.Client) error {
				ds, err := c.Displays(ctx)
				for _, s := range ds {
					dev.Displays = append(dev.Displays, agenttools.Display{ID: s.ID, Width: s.Width, Height: s.Height, Holder: holders[s.ID]})
				}
				return err
			})
		}
		out = append(out, dev)
	}
	return out, nil
}

func (d agentDevices) Screenshot(ctx context.Context, id string, display int) (agenttools.Image, error) {
	var img agenttools.Image
	err := d.guarded(ctx, id, &display, func(c *deviceapi.Client) error {
		f, err := c.Screenshot(ctx, display, 1280)
		if err != nil {
			return err
		}
		img = agenttools.Image{Format: "png", Data: f.PNG, Width: f.Width, Height: f.Height}
		return nil
	})
	return img, err
}

func (d agentDevices) Tap(ctx context.Context, id string, display, x, y int) error {
	return d.guarded(ctx, id, &display, func(c *deviceapi.Client) error { return c.Tap(ctx, display, x, y, true) })
}

func (d agentDevices) Swipe(ctx context.Context, id string, display, x1, y1, x2, y2, ms int) error {
	return d.guarded(ctx, id, &display, func(c *deviceapi.Client) error {
		return c.Swipe(ctx, deviceapi.Swipe{Display: display, X1: x1, Y1: y1, X2: x2, Y2: y2, MS: ms, Wait: true})
	})
}

func (d agentDevices) Key(ctx context.Context, id string, display int, key string) error {
	code, ok := agentKeys[key]
	if !ok {
		return agenttools.ErrInvalid
	}
	return d.guarded(ctx, id, &display, func(c *deviceapi.Client) error { return c.Key(ctx, display, code, 0, true) })
}

func (d agentDevices) Text(ctx context.Context, id string, _ int, text string) error {
	return d.guarded(ctx, id, nil, func(c *deviceapi.Client) error { return c.Commit(ctx, text) })
}

func toUINode(n deviceapi.Node, depth int) agenttools.UINode {
	u := agenttools.UINode{Class: n.Class, Text: n.Text, Desc: n.Desc, Resource: n.ID, Package: n.Package, Clickable: n.Clickable, Enabled: n.Enabled == nil || *n.Enabled, Checked: n.Checked != nil && *n.Checked}
	if len(n.Bounds) == 4 {
		copy(u.Bounds[:], n.Bounds)
	}
	if depth < 40 {
		for _, ch := range n.Children {
			u.Children = append(u.Children, toUINode(ch, depth+1))
		}
	}
	return u
}

func (d agentDevices) UITree(ctx context.Context, id string, display int) (agenttools.UINode, error) {
	root := agenttools.UINode{Class: "display"}
	err := d.guarded(ctx, id, &display, func(c *deviceapi.Client) error {
		t, err := c.Tree(ctx, &display, true)
		if err != nil {
			return err
		}
		for _, w := range t.Windows {
			win := agenttools.UINode{Class: "window", Text: w.Title, Package: w.Package, Focused: w.Focused}
			for _, n := range w.Nodes {
				win.Children = append(win.Children, toUINode(n, 0))
			}
			root.Children = append(root.Children, win)
		}
		return nil
	})
	return root, err
}

var agentActs = map[string]string{"click": "click", "longClick": "longClick", "setText": "setText", "focus": "focus"}

func (d agentDevices) Act(ctx context.Context, id string, display int, sel agenttools.Selector, act agenttools.Action) error {
	req := deviceapi.ActRequest{Value: act.Text}
	req.Text, req.ID, req.Desc, req.Class, req.Display = sel.Text, sel.Resource, sel.Desc, sel.Class, &display
	if sel.Index > 0 {
		req.Index = &sel.Index
	}
	if a, ok := agentActs[act.Kind]; ok {
		req.Action = a
	} else if act.Kind == "scroll" {
		req.Action = "scrollForward"
		if act.Direction == "up" || act.Direction == "left" {
			req.Action = "scrollBackward"
		}
	} else {
		return agenttools.ErrInvalid
	}
	return d.guarded(ctx, id, &display, func(c *deviceapi.Client) error {
		_, err := c.Act(ctx, req)
		return err
	})
}

func (d agentDevices) LaunchApp(ctx context.Context, id string, display int, pkg string) error {
	if d.policy != nil {
		if ok, err := d.policy.AgentsAllowed(ctx, id, pkg); err != nil || !ok {
			return agenttools.ErrDenied
		}
	}
	return d.do(ctx, id, func(c *deviceapi.Client) error {
		_, err := c.Launch(ctx, deviceapi.LaunchRequest{Display: display, Package: pkg})
		return err
	})
}

func (d agentDevices) StopApp(ctx context.Context, id, pkg string) error {
	return d.do(ctx, id, func(c *deviceapi.Client) error {
		return c.Call(ctx, "apps.stop", map[string]string{"package": pkg}, nil)
	})
}

func (d agentDevices) Apps(ctx context.Context, id string) ([]agenttools.App, error) {
	var out []agenttools.App
	err := d.do(ctx, id, func(c *deviceapi.Client) error {
		apps, err := c.Apps(ctx, false)
		for _, a := range apps {
			out = append(out, agenttools.App{Package: a.Package, Label: a.Label, System: a.System})
		}
		return err
	})
	return out, err
}

func (agentDevices) Shell(context.Context, string, agenttools.Command) (agenttools.CommandResult, error) {
	return agenttools.CommandResult{}, agenttools.ErrUnsupported
}
