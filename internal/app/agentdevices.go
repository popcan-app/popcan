package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/deviceerr"
	"github.com/popcan-app/popcan/internal/agenttools/images"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/browsersessions"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/webcontent"
	"github.com/popcan-app/popcan/internal/work"
)

var agentKeys = map[string]int{
	"back": 4, "home": 3, "enter": 66, "delete": 67, "tab": 61, "escape": 111,
	"recents": 187, "power": 26, "volumeUp": 24, "volumeDown": 25,
	"up": 19, "down": 20, "left": 21, "right": 22, "menu": 82, "search": 84,
}

type appGate interface {
	AgentsAllowed(ctx context.Context, pkg string) (bool, error)
	Guarded(ctx context.Context) (map[string]bool, error)
}

const (
	leaseWait = 60 * time.Second
	// longWait is how long a lease takes before what was checked ahead of it is checked again.
	longWait      = 100 * time.Millisecond
	installWait   = 6 * time.Minute
	installPoll   = 250 * time.Millisecond
	maxShotSide   = 4096
	shotLineSlack = 64 << 10
	scrollSwipeMs = 400
	// deviceShell is the device's own HOME, recents and keyboard: every display shows it,
	// so it is never part of a lease.
	deviceShell = deviceapi.SystemApp
)

type settleTimes struct {
	first, quiet, net, max time.Duration
}

var defaultSettle = settleTimes{first: 700 * time.Millisecond, quiet: 400 * time.Millisecond, net: 500 * time.Millisecond, max: 3 * time.Second}

type agentDevices struct {
	m      *fleet.Manager
	ring   *traffic.Ring
	times  settleTimes
	slots  *slots.Manager
	works  *work.Service
	policy appGate
	// sessions are the separate sessions of the browser.
	sessions *browsersessions.Service
	bundled  bundledGuard
	// enter asks the owner when the app's rule says to.
	enter func(ctx context.Context, target string, act asks.Act) error
	// used hears of every app an agent holds, and whether it is known to be there. updating says that an app is being installed.
	used     func(ctx context.Context, targets []string, there bool)
	updating func(pkg string) bool
	// opening hears of an app right before it is launched or brought to the front.
	opening   func(ctx context.Context, target string)
	agentData func(context.Context) bool
	record    func(work, kind string, data any)
	typed     func(ctx context.Context, text string)
	visited   func(ctx context.Context, host string)
	wait      time.Duration
	mask      *signin.Mask
	// front brings a page the display has already to the front, but one that hidden names, and says whether there was one.
	front func(ctx context.Context, display int, hidden func(agenttools.WebPage) bool) (bool, error)
	log   *slog.Logger
	// drove hears of every display the work of ctx is about to use.
	drove func(ctx context.Context, display int)
	// starts is told of apps that end after their start was answered.
	starts *appStarts
	// kept puts the owner's list of apps kept from agents on the phone before a call.
	kept func(ctx context.Context, c *deviceapi.Client) error
}

// agentFleet is the phone as agents and skills reach it: every call is marked as theirs, and none is made before the
// phone has the owner's list.
type agentFleet struct {
	m    deviceDoer
	kept func(ctx context.Context, c *deviceapi.Client) error
}

func (f agentFleet) Do(ctx context.Context, fn func(*deviceapi.Client) error) error {
	return f.m.Do(ctx, func(c *deviceapi.Client) error {
		if f.kept != nil {
			if err := f.kept(ctx, c); err != nil {
				return err
			}
		}
		return fn(c.ForAgent())
	})
}

func (d agentDevices) phone() agentFleet { return agentFleet{m: d.m, kept: d.kept} }

func (d agentDevices) noteTyped(ctx context.Context, text string, err error) error {
	if err == nil && d.typed != nil {
		d.typed(ctx, text)
	}
	return err
}

func (d agentDevices) top(ctx context.Context, display int, all, need bool) (string, error) {
	if err := d.starts.ended(ctx); err != nil {
		return "", err
	}
	var guarded map[string]bool
	if d.policy != nil {
		var err error
		if guarded, err = d.policy.Guarded(ctx); err != nil {
			return "", d.unsure(ctx, "the owner's rules for apps", err)
		}
	}
	if len(guarded) == 0 && !need {
		return "", nil
	}
	var top string
	query := &display
	if all {
		query = nil
	}
	err := d.do(ctx, func(c *deviceapi.Client) error {
		tasks, err := c.Tasks(ctx, query)
		if err != nil {
			return d.unsure(ctx, "the apps on the screen", err)
		}
		seen := map[int]bool{}
		for _, t := range tasks {
			if seen[t.Display] {
				continue
			}
			seen[t.Display] = true
			target := deviceapi.FormatAppTarget(t.Package, t.User)
			if guarded[target] || t.User > 0 && guarded[t.Package] {
				if err := d.may(ctx, target); err != nil {
					return err
				}
			}
			if t.Display == display {
				top = target
			}
		}
		return nil
	})
	return top, err
}

// unsure refuses because something could not be read. The cause is for the owner's log.
func (d agentDevices) unsure(ctx context.Context, what string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if d.log != nil {
		d.log.Warn("agent refused, a check could not be made", "check", what, "err", err)
	}
	return fmt.Errorf("%w: %s could not be read; try again", agenttools.ErrDenied, what)
}

// toFront shows the page Chromium has on the display instead of a new empty tab. Without one, and when it fails, the app
// is started.
func (d agentDevices) toFront(ctx context.Context, display int, pkg string, user int) bool {
	if pkg != agenttools.Browser || user != 0 || d.front == nil {
		return false
	}
	private := map[string]bool{}
	if d.sessions != nil {
		var err error
		if private, err = d.sessions.Others(ctx, sessionScope(ctx)); err != nil {
			return false
		}
	}
	there, err := d.front(ctx, display, func(p agenttools.WebPage) bool { return private[p.Session] || d.bundled.page(p) })
	return there && err == nil
}

func (d agentDevices) may(ctx context.Context, target string) error {
	if err := d.bundled.app(ctx, target); err != nil {
		return err
	}
	if d.policy == nil {
		return nil
	}
	if ok, err := d.policy.AgentsAllowed(ctx, target); err != nil {
		return d.unsure(ctx, "the owner's rule for an app", err)
	} else if !ok {
		return agenttools.ErrDenied
	}
	if d.enter == nil {
		return nil
	}
	return d.enter(ctx, target, asks.Open)
}

func (d agentDevices) ruled(ctx context.Context, targets ...string) error {
	for _, t := range targets {
		if err := d.may(ctx, t); err != nil {
			return err
		}
	}
	return nil
}

// still refuses an app that is being installed. It is asked before the lease, and again after it, since an install looks
// for leases once and then goes on. A run cannot try again by itself, so it waits: the hook of an update starts while the
// installer still ends.
func (d agentDevices) still(ctx context.Context, apps []string) error {
	busy := func() bool {
		return d.updating != nil && slices.ContainsFunc(apps, func(t string) bool {
			pkg, _, _ := strings.Cut(t, "@")
			return d.updating(pkg)
		})
	}
	if !busy() {
		return nil
	}
	if _, run := runs.From(ctx); run {
		for end := time.Now().Add(installWait); time.Now().Before(end); {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(installPoll):
			}
			if !busy() {
				return nil
			}
		}
	}
	return fmt.Errorf("%w: this app is being updated; try again in a minute", agenttools.ErrUnavailable)
}

// leaseAgain takes the lease and, when that took a while, checks again what was allowed before it: meanwhile the owner may
// have changed a rule, and another work may have left its own app in front.
func (d agentDevices) leaseAgain(ctx context.Context, display int, op string, apps []string, res []slots.Resource, again func() error) error {
	from := time.Now()
	if err := d.lease(ctx, display, op, apps, res); err != nil || time.Since(from) < longWait {
		return err
	}
	return again()
}

// opened tells that an app really is in a profile: only a launch that went well shows it.
func (d agentDevices) opened(ctx context.Context, pkg string, user int, err error) error {
	if err == nil && user > 0 && d.used != nil {
		d.used(ctx, []string{deviceapi.FormatAppTarget(pkg, user)}, true)
	}
	return err
}

func (d agentDevices) opens(ctx context.Context, pkg string, user int) {
	if d.opening != nil && pkg != "" {
		d.opening(ctx, deviceapi.FormatAppTarget(pkg, user))
	}
}

func (d agentDevices) lease(ctx context.Context, display int, op string, apps []string, res []slots.Resource) error {
	if d.works == nil {
		return nil
	}
	apps = slices.DeleteFunc(slices.Clone(apps), func(a string) bool { return a == "" || a == deviceShell })
	if err := d.bundled.display(display, slices.Contains(res, slots.Keyboard)); err != nil {
		return err
	}
	if d.slots != nil {
		d.slots.AddDisplay(display)
	}
	wait := d.wait
	if wait <= 0 {
		wait = leaseWait
	}
	if err := d.still(ctx, apps); err != nil {
		return err
	}
	if err := d.works.Use(ctx, display, apps, res, wait); err != nil {
		return leaseErr(err)
	}
	if err := d.still(ctx, apps); err != nil {
		return err
	}
	if d.used != nil && len(apps) > 0 {
		d.used(ctx, apps, op != "launch" && op != "open")
	}
	if d.drove != nil {
		d.drove(ctx, display)
	}
	if w, ok := work.From(ctx); ok && d.record != nil {
		d.record(w.ID, "action", map[string]any{"op": op, "display": display, "apps": apps})
	}
	return nil
}

func (d agentDevices) anyDisplay(ctx context.Context) int {
	if w, ok := work.From(ctx); ok && d.works != nil {
		if n, ok := d.works.DisplayOf(w); ok {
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

func (d agentDevices) guarded(ctx context.Context, display int, op string, mutates bool, res []slots.Resource, f func(*deviceapi.Client) error) error {
	top, err := d.top(ctx, display, op == "text", mutates && d.works != nil)
	if err != nil {
		return err
	}
	var apps []string
	if mutates {
		apps = []string{top}
	}
	if err := d.leaseAgain(ctx, display, op, apps, res, func() error {
		now, err := d.top(ctx, display, op == "text", len(apps) > 0)
		if err == nil && len(apps) > 0 && now != top {
			return fmt.Errorf("%w: another app came to the front while you waited for the phone; look at the screen again", agenttools.ErrUnavailable)
		}
		return err
	}); err != nil {
		return err
	}
	if mutates && op != "key" {
		if err := d.bundled.login(ctx, display, op == "text"); err != nil {
			return err
		}
	}
	return d.do(ctx, f)
}

func (d agentDevices) do(ctx context.Context, f func(*deviceapi.Client) error) error {
	return deviceerr.Map(d.phone().Do(ctx, f))
}

func (d agentDevices) Status(ctx context.Context) (agenttools.DeviceStatus, error) {
	x, err := d.m.Get(ctx)
	if err != nil {
		return agenttools.DeviceStatus{}, deviceerr.Map(err)
	}
	st := agenttools.DeviceStatus{State: string(x.State), Off: d.m.Off(ctx), Displays: []agenttools.Display{}, Features: []string{}, Profiles: []agenttools.Profile{}}
	if x.Connected {
		holders := map[int]string{}
		if d.slots != nil {
			for _, l := range d.slots.Snapshot().Leases {
				holders[l.Display] = l.Holder.Name
			}
		}
		_ = d.m.Do(ctx, func(c *deviceapi.Client) error {
			st.Features = c.Hello().Features
			if ds, err := c.Displays(ctx); err == nil {
				for _, s := range ds {
					if d.bundled.display(s.ID, false) != nil {
						continue
					}
					st.Displays = append(st.Displays, agenttools.Display{ID: s.ID, Width: s.Width, Height: s.Height, Holder: holders[s.ID]})
				}
			}
			if c.Hello().Has(deviceapi.FeatureProfiles) {
				if ps, err := c.Profiles(ctx); err == nil {
					for _, p := range ps {
						st.Profiles = append(st.Profiles, agenttools.Profile{User: p.User, Type: p.Type, Name: p.Name, Running: p.Running, Created: p.Created, Storage: p.Storage})
					}
				}
			}
			return nil
		})
	}
	return st, nil
}

func (d agentDevices) Profiles(ctx context.Context) ([]agenttools.Profile, error) {
	var out []agenttools.Profile
	err := d.do(ctx, func(c *deviceapi.Client) error {
		if !c.Hello().Has(deviceapi.FeatureProfiles) {
			return agenttools.ErrUnsupported
		}
		ps, err := c.Profiles(ctx)
		if err != nil {
			return err
		}
		out = make([]agenttools.Profile, 0, len(ps))
		for _, p := range ps {
			out = append(out, agenttools.Profile{User: p.User, Type: p.Type, Name: p.Name, Running: p.Running, Created: p.Created, Storage: p.Storage})
		}
		return nil
	})
	return out, err
}

func (d agentDevices) EnsureProfile(ctx context.Context, name string) (agenttools.Profile, error) {
	var out agenttools.Profile
	err := d.do(ctx, func(c *deviceapi.Client) error {
		if !c.Hello().Has(deviceapi.FeatureProfiles) {
			return agenttools.ErrUnsupported
		}
		p, err := c.EnsureProfile(ctx, name)
		if err != nil {
			return err
		}
		out = agenttools.Profile{User: p.User, Type: p.Type, Name: p.Name, Running: p.Running, Created: p.Created, Storage: p.Storage}
		return nil
	})
	return out, err
}

func (d agentDevices) FreezeApp(ctx context.Context, pkg string, profile int, frozen bool) error {
	if !agenttools.ValidPackage(pkg) || !agenttools.ValidProfile(profile) {
		return agenttools.ErrInvalid
	}
	if frozen && neverFrozen(pkg, profile) {
		return fmt.Errorf("%w: Chromium is not frozen, because other work and requests use it at the same time", agenttools.ErrDenied)
	}
	target := deviceapi.FormatAppTarget(pkg, profile)
	if err := d.bundled.app(ctx, target); err != nil {
		return err
	}
	if err := d.lease(ctx, d.anyDisplay(ctx), "freeze", []string{target}, nil); err != nil {
		return err
	}
	user := profile
	if user == 0 {
		user = d.leaseUser(ctx, pkg)
	}
	return d.do(ctx, func(c *deviceapi.Client) error {
		if !c.Hello().Has(deviceapi.FeatureAppFreeze) {
			return agenttools.ErrUnsupported
		}
		_, err := c.FreezeApp(ctx, pkg, user, frozen)
		return err
	})
}

func (d agentDevices) Screenshot(ctx context.Context, display int) (agenttools.Image, error) {
	var img agenttools.Image
	err := d.guarded(ctx, display, "screenshot", false, nil, func(c *deviceapi.Client) error {
		var err error
		img, err = d.shoot(ctx, c, display)
		return err
	})
	return img, err
}

func (d agentDevices) shoot(ctx context.Context, c *deviceapi.Client, display int) (agenttools.Image, error) {
	var w, h int
	if ds, err := c.Displays(ctx); err == nil {
		if i := slices.IndexFunc(ds, func(s deviceapi.Display) bool { return s.ID == display }); i >= 0 {
			w, h = ds[i].Width, ds[i].Height
		}
	}
	f, err := d.mask.Shot(ctx, c, display, shotSide(w, h, c.MaxLine()))
	if errors.Is(err, signin.ErrUnsafe) {
		return agenttools.Image{}, fmt.Errorf("%w: a secret Popcan typed may be on this screen and could not be blacked out; read the screen as text", agenttools.ErrRejected)
	}
	if err != nil {
		return agenttools.Image{}, err
	}
	return toDisplayPixels(agenttools.Image{Format: "png", Data: f.PNG, Width: f.Width, Height: f.Height}, w, h), nil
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

func (d agentDevices) Tap(ctx context.Context, display, x, y int) error {
	return d.guarded(ctx, display, "tap", true, nil, func(c *deviceapi.Client) error { return c.Tap(ctx, display, x, y, true) })
}

func (d agentDevices) Swipe(ctx context.Context, display, x1, y1, x2, y2, ms int) error {
	return d.guarded(ctx, display, "swipe", true, nil, func(c *deviceapi.Client) error {
		return c.Swipe(ctx, deviceapi.Swipe{Display: display, X1: x1, Y1: y1, X2: x2, Y2: y2, MS: ms, Wait: true})
	})
}

func (d agentDevices) Key(ctx context.Context, display int, key string) error {
	code, ok := agentKeys[key]
	if !ok {
		return agenttools.ErrInvalid
	}
	if key != "back" && key != "home" {
		if err := d.bundled.login(ctx, display, false); err != nil {
			return err
		}
	}
	return d.guarded(ctx, display, "key", true, nil, func(c *deviceapi.Client) error { return c.Key(ctx, display, code, 0, true) })
}

func (d agentDevices) Text(ctx context.Context, display int, text string) error {
	return d.noteTyped(ctx, text, d.guarded(ctx, display, "text", true, []slots.Resource{slots.Keyboard}, func(c *deviceapi.Client) error { return c.Commit(ctx, display, text) }))
}

func uiNode(n deviceapi.Node) agenttools.UINode {
	u := agenttools.UINode{Class: n.Class, Role: n.Role, Name: n.Name, Text: n.Text, Desc: n.Desc, Resource: n.ID, Package: n.Package, Clickable: n.Clickable, Enabled: n.Enabled == nil || *n.Enabled, Checked: n.Checked != nil && *n.Checked, Focused: n.Focused, Selected: n.Selected, Hidden: n.Visible != nil && !*n.Visible, Sensitive: n.Sensitive}
	if len(n.Bounds) == 4 {
		copy(u.Bounds[:], n.Bounds)
	}
	return u
}

func toUINode(n deviceapi.Node, depth int) agenttools.UINode {
	u := uiNode(n)
	if depth < 40 {
		for _, ch := range n.Children {
			u.Children = append(u.Children, toUINode(ch, depth+1))
		}
	}
	return u
}

func (d agentDevices) UITree(ctx context.Context, display int) (agenttools.UINode, error) {
	root := agenttools.UINode{Class: "display"}
	err := d.guarded(ctx, display, "tree", false, nil, func(c *deviceapi.Client) error {
		t, err := c.Tree(ctx, &display, true)
		if err != nil {
			return err
		}
		if len(t.Windows) == 0 && display != 0 {
			if ds, err := c.Displays(ctx); err == nil && !slices.ContainsFunc(ds, func(x deviceapi.Display) bool { return x.ID == display }) {
				return agenttools.ErrNotFound
			}
		}
		t = d.mask.Tree(t)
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
		root.Truncated, root.Moving = t.Truncated, t.Moving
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

func (d agentDevices) Act(ctx context.Context, display int, sel agenttools.Selector, act agenttools.Action) error {
	req := deviceapi.ActRequest{Value: act.Text}
	req.Text, req.ID, req.Desc, req.Class, req.Role, req.Name, req.Exact, req.Display = sel.Text, sel.Resource, sel.Desc, sel.Class, sel.Role, sel.Name, sel.Exact, &display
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
	err := d.guarded(ctx, display, "act", true, nil, func(c *deviceapi.Client) error {
		req := req
		if sel.Class != "" && !strings.Contains(sel.Class, ".") {
			t, err := c.Tree(ctx, &display, false)
			if err != nil {
				return err
			}
			req.Class = "android.widget." + sel.Class
			if n, before := onScreen(t, sel); n != nil {
				req.Class, req.Index = n.Class, nil
				if before > 0 {
					req.Index = &before
				}
			}
		}
		if act.Kind == "scroll" && (act.Direction == "left" || act.Direction == "right") {
			return scrollBySwipe(ctx, c, req, act.Direction)
		}
		_, err := c.Act(ctx, req)
		if act.Kind == "scroll" && deviceapi.Code(err) == "rejected" {
			return scrollBySwipe(ctx, c, req, cmp.Or(act.Direction, "down"))
		}
		if deviceapi.Code(err) == "rejected" {
			return deviceerr.Refused(err, "the element refused "+act.Kind)
		}
		return deviceerr.Element(err)
	})
	if act.Kind != "setText" {
		return err
	}
	return d.noteTyped(ctx, act.Text, err)
}

// onScreen finds the element a selector describes by the rules of Selector.Match, and counts the matches of the same full
// class before it: the phone takes only full classes, and looks for the element again itself when it acts.
func onScreen(t deviceapi.Tree, sel agenttools.Selector) (hit *deviceapi.Node, before int) {
	var classes []string
	var find func(ns []deviceapi.Node) bool
	find = func(ns []deviceapi.Node) bool {
		for i := range ns {
			n := &ns[i]
			if (n.Visible == nil || *n.Visible) && sel.Match(uiNode(*n)) {
				if len(classes) == sel.Index {
					hit = n
					return true
				}
				classes = append(classes, n.Class)
			}
			if find(n.Children) {
				return true
			}
		}
		return false
	}
	for _, w := range t.Windows {
		if find(w.Nodes) {
			break
		}
	}
	if hit == nil {
		return nil, 0
	}
	for _, c := range classes {
		if c == hit.Class {
			before++
		}
	}
	return hit, before
}

func scrollBySwipe(ctx context.Context, c *deviceapi.Client, req deviceapi.ActRequest, direction string) error {
	at := 0
	if req.Index != nil {
		at = *req.Index
	}
	matches, err := c.Find(ctx, req.Selector, at+1)
	if err != nil {
		return err
	}
	if len(matches) <= at || len(matches[at].Bounds) != 4 {
		return agenttools.ErrNotFound
	}
	sw, ok := scrollSwipe(*req.Display, [4]int(matches[at].Bounds), direction)
	if !ok {
		return fmt.Errorf("%w: the element refused scroll", agenttools.ErrRejected)
	}
	if err := c.Swipe(ctx, sw); err != nil {
		if deviceapi.Code(err) == "rejected" {
			return deviceerr.Refused(err, "the element refused scroll")
		}
		return err
	}
	return nil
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

func (d agentDevices) leaseUser(ctx context.Context, pkg string) int {
	if d.works == nil || pkg == "" {
		return 0
	}
	w, ok := work.From(ctx)
	if !ok {
		return 0
	}
	return d.works.UserOf(w, pkg)
}

func (d agentDevices) LaunchApp(ctx context.Context, display int, pkg string, profile int) error {
	return d.launch(ctx, display, pkg, profile, false)
}

// RestartApp refuses the browser: its one process has the pages of every display and session.
func (d agentDevices) RestartApp(ctx context.Context, display int, pkg string, profile int) error {
	if pkg == agenttools.Browser {
		return fmt.Errorf("%w: the browser has the pages of every display and is not started afresh; open the address with web_navigate", agenttools.ErrInvalid)
	}
	return d.launch(ctx, display, pkg, profile, true)
}

func (d agentDevices) launch(ctx context.Context, display int, pkg string, profile int, fresh bool) error {
	if !agenttools.ValidPackage(pkg) || !agenttools.ValidProfile(profile) {
		return agenttools.ErrInvalid
	}
	target := deviceapi.FormatAppTarget(pkg, profile)
	if err := d.may(ctx, target); err != nil {
		return err
	}
	if err := d.leaseAgain(ctx, display, "launch", []string{target}, nil, func() error { return d.may(ctx, target) }); err != nil {
		return err
	}
	user := profile
	if user == 0 {
		user = d.leaseUser(ctx, pkg)
	}
	d.opens(ctx, pkg, user)
	if d.toFront(ctx, display, pkg, user) {
		return nil
	}
	if fresh && display != slots.MainDisplay && d.slots != nil && d.slots.Snapshot().OwnerPresent {
		if _, shown := d.slots.Shows(ctx, []string{deviceapi.FormatAppTarget(pkg, user)}); shown {
			return fmt.Errorf("%w: the owner is using this app on the main screen, so it is not stopped; try again later", agenttools.ErrUnavailable)
		}
	}
	return d.opened(ctx, pkg, user, d.startApp(ctx, pkg, user, func(c *deviceapi.Client) error {
		if fresh {
			if err := c.StopAppUser(ctx, pkg, user); err != nil {
				return err
			}
		}
		_, err := c.Launch(ctx, deviceapi.LaunchRequest{Display: display, Package: pkg, User: user})
		return err
	}))
}

func (d agentDevices) TopApp(ctx context.Context, display int) (string, error) {
	if err := d.lease(ctx, display, "tasks", nil, nil); err != nil {
		return "", err
	}
	var top string
	err := d.do(ctx, func(c *deviceapi.Client) error {
		tasks, err := c.Tasks(ctx, &display)
		if t, ok := deviceapi.Foreground(tasks, display); ok {
			top = deviceapi.FormatAppTarget(t.Package, t.User)
		}
		return err
	})
	return top, err
}

func (d agentDevices) Open(ctx context.Context, display int, o agenttools.Open) error {
	target := o.Target()
	if !o.Valid() || target == "" {
		return agenttools.ErrInvalid
	}
	policyTarget := target
	if o.Profile > 0 {
		policyTarget = deviceapi.FormatAppTarget(target, o.Profile)
	}
	if err := d.may(ctx, policyTarget); err != nil {
		return err
	}
	if err := d.leaseAgain(ctx, display, "open", []string{policyTarget}, nil, func() error { return d.may(ctx, policyTarget) }); err != nil {
		return err
	}
	user := o.Profile
	if user == 0 {
		user = d.leaseUser(ctx, o.Package)
	}
	if o.URI == "" && d.toFront(ctx, display, o.Package, user) {
		return nil
	}
	use, done, err := d.session(ctx, o.Session, true)
	if err != nil {
		return err
	}
	err = d.opened(ctx, o.Package, user, d.startApp(ctx, o.Package, user, func(c *deviceapi.Client) error {
		if use.Name != "" {
			return openIn(ctx, c, display, o.URI, use.Profile)
		}
		d.opens(ctx, o.Package, user)
		component, err := c.Launch(ctx, deviceapi.LaunchRequest{Display: display, Package: o.Package, User: user, URI: o.URI, Action: o.Action, Type: o.Type})
		if pkg, _, ok := strings.Cut(component, "/"); ok && err == nil && pkg != o.Package {
			d.opens(ctx, pkg, user)
		}
		return err
	}))
	done(err)
	if u, perr := url.Parse(o.URI); err == nil && perr == nil && u.Scheme == "https" && d.visited != nil {
		d.visited(ctx, u.Hostname())
	}
	return err
}

func openIn(ctx context.Context, c *deviceapi.Client, display int, uri, session string) error {
	if !c.Hello().Has(deviceapi.FeatureBrowserSessions) {
		return fmt.Errorf("%w: separate browser sessions are not supported by this phone yet", agenttools.ErrUnsupported)
	}
	return webcontent.Window(ctx, c, display, uri, false, session)
}

const pasteKey = 279

func (d agentDevices) Paste(ctx context.Context, display int, text string) error {
	return d.noteTyped(ctx, text, d.guarded(ctx, display, "paste", true, []slots.Resource{slots.Clipboard}, func(c *deviceapi.Client) error {
		if err := c.ClipboardSet(ctx, text, true); err != nil {
			return err
		}
		err := c.Key(ctx, display, pasteKey, 0, true)
		return errors.Join(err, c.ClipboardClear(context.WithoutCancel(ctx)))
	}))
}

func (d agentDevices) Atomic(ctx context.Context, on bool) error {
	if d.works == nil {
		return nil
	}
	return leaseErr(d.works.Atomic(ctx, on))
}

func (d agentDevices) StopApp(ctx context.Context, pkg string, profile int) error {
	if !agenttools.ValidPackage(pkg) || !agenttools.ValidProfile(profile) {
		return agenttools.ErrInvalid
	}
	target := deviceapi.FormatAppTarget(pkg, profile)
	if err := d.bundled.app(ctx, target); err != nil {
		return err
	}
	if err := d.lease(ctx, d.anyDisplay(ctx), "stop", []string{target}, nil); err != nil {
		return err
	}
	user := profile
	if user == 0 {
		user = d.leaseUser(ctx, pkg)
	}
	return d.do(ctx, func(c *deviceapi.Client) error {
		return c.StopAppUser(ctx, pkg, user)
	})
}

func (d agentDevices) Apps(ctx context.Context, profile int) ([]agenttools.App, error) {
	if !agenttools.ValidProfile(profile) {
		return nil, agenttools.ErrInvalid
	}
	var out []agenttools.App
	err := d.do(ctx, func(c *deviceapi.Client) error {
		apps, err := c.Apps(ctx, false)
		for _, a := range apps {
			out = append(out, agenttools.App{Package: a.Package, Label: a.Label, System: a.System})
		}
		return err
	})
	return out, err
}

func (d agentDevices) Settle(ctx context.Context, display int) time.Duration {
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
	events, stop, err := d.m.Subscribe(ctx)
	if err != nil {
		return 0
	}
	defer stop()
	_ = d.m.Do(ctx, func(c *deviceapi.Client) error { return c.UIWatch(ctx) })
	var flows <-chan traffic.Flow
	if d.ring != nil {
		ch, unsub := d.ring.Subscribe()
		defer unsub()
		flows = ch
	}
	t.wait(ctx, display, events, flows)
	return time.Since(start)
}

// wait returns once neither the display nor the network said anything for long enough.
func (t settleTimes) wait(ctx context.Context, display int, events <-chan deviceapi.Event, flows <-chan traffic.Flow) {
	ui, net := time.NewTimer(t.first), time.NewTimer(t.net)
	defer ui.Stop()
	defer net.Stop()
	uiDone, netDone := false, false
	for !uiDone || !netDone {
		select {
		case <-ctx.Done():
			return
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
		case _, ok := <-flows:
			if !ok {
				flows = nil
				continue
			}
			net.Reset(t.net)
			netDone = false
		case <-ui.C:
			uiDone = true
		case <-net.C:
			netDone = true
		}
	}
}

// watchAgain is well inside the lease of 30 s that the phone gives a watch.
const watchAgain = 10 * time.Second

func (d agentDevices) WatchScreen(ctx context.Context, display int) (<-chan struct{}, func(), error) {
	if d.m == nil {
		return nil, nil, agenttools.ErrUnavailable
	}
	ctx, cancel := context.WithCancel(ctx)
	events, stop, err := d.m.Subscribe(ctx)
	if err != nil {
		cancel()
		return nil, nil, deviceerr.Map(err)
	}
	watch := func() error {
		return d.m.Do(ctx, func(c *deviceapi.Client) error { return c.UIWatch(ctx) })
	}
	if err := watch(); err != nil {
		stop()
		cancel()
		return nil, nil, deviceerr.Map(err)
	}
	changed := make(chan struct{}, 1)
	go func() {
		defer close(changed)
		defer stop()
		again := time.NewTicker(watchAgain)
		defer again.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-again.C:
				if watch() != nil {
					return
				}
			case ev, ok := <-events:
				if !ok {
					return
				}
				if ev.Name != deviceapi.EventUIChanged {
					continue
				}
				if u, err := deviceapi.DecodeUIChanged(ev.Data); err != nil || u.Display != display {
					continue
				}
				select {
				case changed <- struct{}{}:
				default:
				}
			}
		}
	}()
	return changed, cancel, nil
}
