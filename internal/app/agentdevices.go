package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/images"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/work"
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

const (
	leaseWait     = 60 * time.Second
	maxShotSide   = 4096
	shotLineSlack = 64 << 10
	scrollSwipeMs = 400
	// deviceShell is the device's own HOME, recents and keyboard: every display shows it,
	// so it is never part of a lease.
	deviceShell = "app.popcan.device"
)

type settleTimes struct {
	first, quiet, net, max time.Duration
}

var defaultSettle = settleTimes{first: 700 * time.Millisecond, quiet: 400 * time.Millisecond, net: 500 * time.Millisecond, max: 3 * time.Second}

type agentDevices struct {
	m         *fleet.Manager
	ring      *traffic.Ring
	times     settleTimes
	slots     *slots.Manager
	works     *work.Service
	policy    appGate
	agentData func(context.Context) bool
	record    func(work, kind string, data any)
	typed     func(ctx context.Context, text string)
	wait      time.Duration
}

func (d agentDevices) noteTyped(ctx context.Context, text string, err error) error {
	if err == nil && d.typed != nil {
		d.typed(ctx, text)
	}
	return err
}

// top checks that no blocked app is on top (of display, or of every display when all is
// set, as text goes to the focused field wherever it is) and returns display's top app.
func (d agentDevices) top(ctx context.Context, id string, display int, all, need bool) (string, error) {
	var blocked map[string]bool
	if d.policy != nil {
		var err error
		if blocked, err = d.policy.Blocked(ctx, id); err != nil {
			return "", agenttools.ErrDenied
		}
	}
	if len(blocked) == 0 && !need {
		return "", nil
	}
	var top string
	query := &display
	if all {
		query = nil
	}
	err := d.do(ctx, id, func(c *deviceapi.Client) error {
		tasks, err := c.Tasks(ctx, query)
		if err != nil {
			return agenttools.ErrDenied
		}
		seen := map[int]bool{}
		for _, t := range tasks {
			if seen[t.Display] {
				continue
			}
			seen[t.Display] = true
			if blocked[t.Package] {
				return agenttools.ErrDenied
			}
			if t.Display == display {
				top = t.Package
			}
		}
		return nil
	})
	return top, err
}

// lease is the gate of every device call: the work in ctx must hold the display, the apps
// and the resources, growing its lease or queueing for it.
func (d agentDevices) lease(ctx context.Context, id string, display int, op string, apps []string, res []slots.Resource) error {
	if d.works == nil {
		return nil
	}
	apps = slices.DeleteFunc(slices.Clone(apps), func(a string) bool { return a == "" || a == deviceShell })
	if d.slots != nil {
		d.slots.AddDisplay(id, display)
	}
	wait := d.wait
	if wait <= 0 {
		wait = leaseWait
	}
	if err := d.works.Use(ctx, id, display, apps, res, wait); err != nil {
		return leaseErr(err)
	}
	if w, ok := work.From(ctx); ok && d.record != nil {
		d.record(w.ID, "action", map[string]any{"op": op, "device": id, "display": display, "apps": apps})
	}
	return nil
}

// anyDisplay is the display the work already holds on a device, else display 0.
func (d agentDevices) anyDisplay(ctx context.Context, id string) int {
	if w, ok := work.From(ctx); ok && d.works != nil {
		if n, ok := d.works.DisplayOf(w, id); ok {
			return n
		}
	}
	return 0
}

func leaseErr(err error) error {
	var q *work.Queued
	if errors.As(err, &q) || errors.Is(err, work.ErrNoLease) || errors.Is(err, work.ErrEnded) ||
		errors.Is(err, slots.ErrRevoked) || errors.Is(err, slots.ErrPreempted) || errors.Is(err, slots.ErrDisplayLost) || errors.Is(err, slots.ErrQueueFull) || errors.Is(err, slots.ErrInvalid) {
		return errors.Join(agenttools.ErrLease, err)
	}
	return err
}

func (d agentDevices) guarded(ctx context.Context, id string, display int, op string, mutates bool, res []slots.Resource, f func(*deviceapi.Client) error) error {
	top, err := d.top(ctx, id, display, op == "text", mutates && d.works != nil)
	if err != nil {
		return err
	}
	var apps []string
	if mutates {
		apps = []string{top}
	}
	if err := d.lease(ctx, id, display, op, apps, res); err != nil {
		return err
	}
	return d.do(ctx, id, f)
}

func mapDeviceErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, agenttools.ErrUnsupported), errors.Is(err, agenttools.ErrInvalid), errors.Is(err, agenttools.ErrDenied), errors.Is(err, agenttools.ErrLease),
		errors.Is(err, agenttools.ErrRejected), errors.Is(err, agenttools.ErrNotFound):
		return err
	case errors.Is(err, deviceapi.ErrInvalid):
		return agenttools.ErrInvalid
	case errors.Is(err, devices.ErrNotFound):
		return agenttools.ErrNotFound
	case deviceapi.Code(err) == "not_found":
		return agenttools.ErrNotFound
	case deviceapi.Code(err) == "invalid_params":
		return agenttools.ErrInvalid
	case deviceapi.Code(err) == "rejected":
		if e, ok := errors.AsType[*deviceapi.Error](err); ok && e.Obscured != nil {
			return fmt.Errorf("%w: %s", agenttools.ErrRejected, obscuredText(e.Obscured))
		}
		return fmt.Errorf("%w: nothing on the display took the action", agenttools.ErrRejected)
	}
	return errors.Join(agenttools.ErrUnavailable, err)
}

func obscuredText(o *deviceapi.Obscured) string {
	if o.UID%100000 >= 10000 {
		by := fmt.Sprintf("a window of uid %d", o.UID)
		if o.Package != "" {
			by = fmt.Sprintf("a window of %s (uid %d)", o.Package, o.UID)
		}
		return "Android dropped the touch because " + by + " covers that point: read the screen before acting again"
	}
	by := fmt.Sprintf("a system window (uid %d)", o.UID)
	if o.Window != "" {
		by = fmt.Sprintf("the system window %q (uid %d)", o.Window, o.UID)
	}
	return "Android dropped the touch because " + by + " covers that point: read the screen before acting again"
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
	err := d.guarded(ctx, id, display, "screenshot", false, nil, func(c *deviceapi.Client) error {
		var w, h int
		if ds, err := c.Displays(ctx); err == nil {
			if i := slices.IndexFunc(ds, func(s deviceapi.Display) bool { return s.ID == display }); i >= 0 {
				w, h = ds[i].Width, ds[i].Height
			}
		}
		f, err := c.Screenshot(ctx, display, shotSide(w, h, c.MaxLine()))
		if err != nil {
			return err
		}
		img = agenttools.Image{Format: "png", Data: f.PNG, Width: f.Width, Height: f.Height}
		img = toDisplayPixels(img, w, h)
		return nil
	})
	return img, err
}

func shotSide(w, h, maxLine int) int {
	if w <= 0 || h <= 0 {
		return maxShotSide
	}
	budget := float64(maxLine-shotLineSlack) * 3 / 4 / 4
	scale := min(1, math.Sqrt(budget/float64(w*h)))
	return max(1, min(maxShotSide, int(float64(max(w, h))*scale)))
}

func toDisplayPixels(img agenttools.Image, w, h int) agenttools.Image {
	if w <= 0 || h <= 0 || (img.Width == w && img.Height == h) {
		return img
	}
	if !sameAspect(img.Width, img.Height, w, h) {
		if !sameAspect(img.Width, img.Height, h, w) {
			return img
		}
		w, h = h, w
	}
	pic, _, err := images.Decode(img.Data)
	if err != nil {
		return img
	}
	if pic, err = images.Resize(pic, w, h); err != nil {
		return img
	}
	data, err := images.Encode(pic, "png", 0)
	if err != nil {
		return img
	}
	return agenttools.Image{Format: "png", Data: data, Width: w, Height: h}
}

func sameAspect(w1, h1, w2, h2 int) bool {
	if w1 <= 0 || h1 <= 0 {
		return false
	}
	d := w1*h2 - w2*h1
	return max(d, -d)*50 <= w2*h1
}

func (d agentDevices) Tap(ctx context.Context, id string, display, x, y int) error {
	return d.guarded(ctx, id, display, "tap", true, nil, func(c *deviceapi.Client) error { return c.Tap(ctx, display, x, y, true) })
}

func (d agentDevices) Swipe(ctx context.Context, id string, display, x1, y1, x2, y2, ms int) error {
	return d.guarded(ctx, id, display, "swipe", true, nil, func(c *deviceapi.Client) error {
		return c.Swipe(ctx, deviceapi.Swipe{Display: display, X1: x1, Y1: y1, X2: x2, Y2: y2, MS: ms, Wait: true})
	})
}

func (d agentDevices) Key(ctx context.Context, id string, display int, key string) error {
	code, ok := agentKeys[key]
	if !ok {
		return agenttools.ErrInvalid
	}
	return d.guarded(ctx, id, display, "key", true, nil, func(c *deviceapi.Client) error { return c.Key(ctx, display, code, 0, true) })
}

func (d agentDevices) Text(ctx context.Context, id string, display int, text string) error {
	return d.noteTyped(ctx, text, d.guarded(ctx, id, display, "text", true, []slots.Resource{slots.Keyboard}, func(c *deviceapi.Client) error { return c.Commit(ctx, text) }))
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
	err := d.guarded(ctx, id, display, "tree", false, nil, func(c *deviceapi.Client) error {
		t, err := c.Tree(ctx, &display, true)
		if err != nil {
			return err
		}
		wins := slices.Clone(t.Windows)
		slices.SortStableFunc(wins, func(a, b deviceapi.Window) int { return windowRank(a) - windowRank(b) })
		for _, w := range wins {
			win := agenttools.UINode{Class: "window", Text: w.Title, Package: w.Package, Focused: w.Focused}
			if len(w.Bounds) == 4 {
				copy(win.Bounds[:], w.Bounds)
			}
			for _, n := range w.Nodes {
				win.Children = append(win.Children, toUINode(n, 0))
			}
			root.Children = append(root.Children, win)
		}
		root.Truncated = t.Truncated
		return nil
	})
	return root, err
}

func windowRank(w deviceapi.Window) int {
	switch {
	case w.Type == "application" && w.Focused:
		return 0
	case w.Type == "application":
		return 1
	case w.Type == "system":
		return 3
	}
	return 2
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
	err := d.guarded(ctx, id, display, "act", true, nil, func(c *deviceapi.Client) error {
		if act.Kind == "scroll" && (act.Direction == "left" || act.Direction == "right") {
			return scrollBySwipe(ctx, c, req, act.Direction)
		}
		_, err := c.Act(ctx, req)
		if act.Kind == "scroll" && deviceapi.Code(err) == "rejected" {
			return scrollBySwipe(ctx, c, req, cmp.Or(act.Direction, "down"))
		}
		if deviceapi.Code(err) == "rejected" {
			return refusedErr(err, act.Kind)
		}
		return err
	})
	if act.Kind != "setText" {
		return err
	}
	return d.noteTyped(ctx, act.Text, err)
}

func scrollBySwipe(ctx context.Context, c *deviceapi.Client, req deviceapi.ActRequest, direction string) error {
	matches, err := c.Find(ctx, req.Selector, 1)
	if err != nil {
		return err
	}
	if len(matches) == 0 || len(matches[0].Bounds) != 4 {
		return agenttools.ErrNotFound
	}
	sw, ok := scrollSwipe(*req.Display, [4]int(matches[0].Bounds), direction)
	if !ok {
		return fmt.Errorf("%w: the element refused scroll", agenttools.ErrRejected)
	}
	if err := c.Swipe(ctx, sw); err != nil {
		if deviceapi.Code(err) == "rejected" {
			return refusedErr(err, "scroll")
		}
		return err
	}
	return nil
}

func refusedErr(err error, kind string) error {
	if e, ok := errors.AsType[*deviceapi.Error](err); ok && e.Obscured != nil {
		return fmt.Errorf("%w: %s", agenttools.ErrRejected, obscuredText(e.Obscured))
	}
	return fmt.Errorf("%w: the element refused %s", agenttools.ErrRejected, kind)
}

func scrollSwipe(display int, b [4]int, direction string) (deviceapi.Swipe, bool) {
	w, h := b[2]-b[0], b[3]-b[1]
	if w <= 1 || h <= 1 {
		return deviceapi.Swipe{}, false
	}
	cx, cy := b[0]+w/2, b[1]+h/2
	dx, dy := w*35/100, h*35/100
	s := deviceapi.Swipe{Display: display, MS: scrollSwipeMs, Wait: true}
	switch direction {
	case "down":
		s.X1, s.Y1, s.X2, s.Y2 = cx, cy+dy, cx, cy-dy
	case "up":
		s.X1, s.Y1, s.X2, s.Y2 = cx, cy-dy, cx, cy+dy
	case "right":
		s.X1, s.Y1, s.X2, s.Y2 = cx+dx, cy, cx-dx, cy
	case "left":
		s.X1, s.Y1, s.X2, s.Y2 = cx-dx, cy, cx+dx, cy
	default:
		return deviceapi.Swipe{}, false
	}
	return s, true
}

func (d agentDevices) leaseUser(ctx context.Context, id, pkg string) int {
	if d.works == nil || pkg == "" {
		return 0
	}
	w, ok := work.From(ctx)
	if !ok {
		return 0
	}
	return d.works.UserOf(w, id, pkg)
}

func (d agentDevices) LaunchApp(ctx context.Context, id string, display int, pkg string) error {
	if d.policy != nil {
		if ok, err := d.policy.AgentsAllowed(ctx, id, pkg); err != nil || !ok {
			return agenttools.ErrDenied
		}
	}
	if err := d.lease(ctx, id, display, "launch", []string{pkg}, nil); err != nil {
		return err
	}
	user := d.leaseUser(ctx, id, pkg)
	return d.do(ctx, id, func(c *deviceapi.Client) error {
		_, err := c.Launch(ctx, deviceapi.LaunchRequest{Display: display, Package: pkg, User: user})
		return err
	})
}

func (d agentDevices) TopApp(ctx context.Context, id string, display int) (string, error) {
	if err := d.lease(ctx, id, display, "tasks", nil, nil); err != nil {
		return "", err
	}
	var top string
	err := d.do(ctx, id, func(c *deviceapi.Client) error {
		tasks, err := c.Tasks(ctx, &display)
		if t, ok := deviceapi.Foreground(tasks, display); ok {
			top = t.Package
		}
		return err
	})
	return top, err
}

func (d agentDevices) Open(ctx context.Context, id string, display int, o agenttools.Open) error {
	target := o.Target()
	if !o.Valid() || target == "" {
		return agenttools.ErrInvalid
	}
	if d.policy != nil {
		if ok, err := d.policy.AgentsAllowed(ctx, id, target); err != nil || !ok {
			return agenttools.ErrDenied
		}
	}
	if err := d.lease(ctx, id, display, "open", []string{target}, nil); err != nil {
		return err
	}
	user := d.leaseUser(ctx, id, o.Package)
	return d.do(ctx, id, func(c *deviceapi.Client) error {
		_, err := c.Launch(ctx, deviceapi.LaunchRequest{Display: display, Package: o.Package, User: user, URI: o.URI, Action: o.Action, Type: o.Type})
		return err
	})
}

const pasteKey = 279

func (d agentDevices) Paste(ctx context.Context, id string, display int, text string) error {
	return d.noteTyped(ctx, text, d.guarded(ctx, id, display, "paste", true, []slots.Resource{slots.Clipboard}, func(c *deviceapi.Client) error {
		if err := c.ClipboardSet(ctx, text, true); err != nil {
			return err
		}
		err := c.Key(ctx, display, pasteKey, 0, true)
		return errors.Join(err, c.ClipboardClear(context.WithoutCancel(ctx)))
	}))
}

func (d agentDevices) Atomic(ctx context.Context, id string, on bool) error {
	if d.works == nil {
		return nil
	}
	return leaseErr(d.works.Atomic(ctx, id, on))
}

func (d agentDevices) StopApp(ctx context.Context, id, pkg string) error {
	if err := d.lease(ctx, id, d.anyDisplay(ctx, id), "stop", []string{pkg}, nil); err != nil {
		return err
	}
	user := d.leaseUser(ctx, id, pkg)
	return d.do(ctx, id, func(c *deviceapi.Client) error {
		return c.StopAppUser(ctx, pkg, user)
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

// Settle waits until the display is quiet after an action: no ui.changed for it for
// quiet (first longer, as the device sends a change 300 ms after it happens) and no
// finished flow of the device for net, at most max.
func (d agentDevices) Settle(ctx context.Context, id string, display int) time.Duration {
	t := d.times
	if t.max <= 0 {
		t = defaultSettle
	}
	start := time.Now()
	if d.m == nil {
		return 0
	}
	ctx, cancel := context.WithTimeout(ctx, t.max)
	defer cancel()
	events, stop, err := d.m.Subscribe(ctx, id)
	if err != nil {
		return 0
	}
	defer stop()
	_ = d.m.Do(ctx, id, func(c *deviceapi.Client) error { return c.UIWatch(ctx) })
	var flows <-chan traffic.Flow
	if d.ring != nil {
		ch, unsub := d.ring.Subscribe()
		defer unsub()
		flows = ch
	}
	ui, net := time.NewTimer(t.first), time.NewTimer(t.net)
	defer ui.Stop()
	defer net.Stop()
	uiDone, netDone := false, false
	for !uiDone || !netDone {
		select {
		case <-ctx.Done():
			return time.Since(start)
		case ev, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			if ev.Name != deviceapi.EventUIChanged {
				continue
			}
			if u, err := deviceapi.DecodeUIChanged(ev.Data); err == nil && u.Display == display {
				ui.Reset(t.quiet)
				uiDone = false
			}
		case f, ok := <-flows:
			if !ok {
				flows = nil
				continue
			}
			if f.Device == id {
				net.Reset(t.net)
				netDone = false
			}
		case <-ui.C:
			uiDone = true
		case <-net.C:
			netDone = true
		}
	}
	return time.Since(start)
}
