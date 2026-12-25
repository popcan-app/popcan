package deviceapi

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
)

type Rotation string

func (r *Rotation) UnmarshalJSON(b []byte) error {
	var n int
	if json.Unmarshal(b, &n) == nil && n >= 0 && n <= 3 {
		*r = Rotation(strconv.Itoa(n))
		return nil
	}
	var s string
	if json.Unmarshal(b, &s) == nil {
		if _, err := Rotation(s).param(); err == nil {
			*r = Rotation(s)
			return nil
		}
	}
	*r = ""
	return nil
}

func (r Rotation) MarshalJSON() ([]byte, error) {
	if r == "" {
		return []byte(`""`), nil
	}
	v, err := r.param()
	if err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

func (r Rotation) param() (any, error) {
	switch r {
	case "auto":
		return "auto", nil
	case "0", "1", "2", "3":
		n, _ := strconv.Atoi(string(r))
		return n, nil
	}
	return nil, ErrInvalid
}

func (c *Client) Ping(ctx context.Context) (int, error) {
	var out struct {
		Version int `json:"version"`
	}
	err := c.Call(ctx, "ping", nil, &out)
	return out.Version, err
}

func (c *Client) Displays(ctx context.Context) ([]Display, error) {
	var out struct {
		Displays []Display `json:"displays"`
	}
	err := c.Call(ctx, "display.list", nil, &out)
	return slices.DeleteFunc(capSlice(out.Displays, 64), func(d Display) bool { return d.ID != 0 && !d.Popcan }), err
}

func (c *Client) CreateDisplay(ctx context.Context, spec DisplaySpec) (Display, error) {
	var out Display
	err := c.Call(ctx, "display.create", spec, &out)
	return out, err
}

func (c *Client) RemoveDisplay(ctx context.Context, id int) error {
	return c.Call(ctx, "display.remove", map[string]int{"id": id}, nil)
}

func (c *Client) Screenshot(ctx context.Context, id, maxSize int) (Frame, error) {
	p := map[string]int{"id": id}
	if maxSize > 0 {
		p["maxSize"] = maxSize
	}
	var out Frame
	err := c.Call(ctx, "display.screenshot", p, &out)
	if err == nil && len(out.PNG) == 0 {
		err = ErrProtocol
	}
	return out, err
}

func (c *Client) Tap(ctx context.Context, display, x, y int, wait bool) error {
	_, err := c.SendTap(ctx, display, x, y, wait)
	return err
}

func (c *Client) Swipe(ctx context.Context, s Swipe) error {
	_, err := c.SendSwipe(ctx, s)
	return err
}

// SendTap also says whether the outcome is pending: sent without waiting, and not known yet whether a window takes it.
func (c *Client) SendTap(ctx context.Context, display, x, y int, wait bool) (pending bool, err error) {
	return c.touch(ctx, "input.tap", map[string]any{"display": display, "x": x, "y": y, "wait": wait})
}

func (c *Client) SendSwipe(ctx context.Context, s Swipe) (pending bool, err error) {
	return c.touch(ctx, "input.swipe", s)
}

func (c *Client) touch(ctx context.Context, method string, p any) (bool, error) {
	var out struct {
		Pending bool `json:"pending"`
	}
	err := c.Call(ctx, method, p, &out)
	return out.Pending, err
}

func (c *Client) Touch(ctx context.Context, display int, events []TouchEvent, wait bool) error {
	return c.Call(ctx, "input.touch", map[string]any{"display": display, "events": events, "wait": wait}, nil)
}

func (c *Client) Key(ctx context.Context, display, code, meta int, wait bool) error {
	return c.Call(ctx, "input.key", map[string]any{"display": display, "code": code, "meta": meta, "wait": wait}, nil)
}

// Commit types into the app that has the keyboard. The text of an agent names its display and goes nowhere else; the
// owner's does not, since the phone gives only that to an app without a text field, such as a terminal or a game.
func (c *Client) Commit(ctx context.Context, display int, text string) error {
	return c.Call(ctx, "ime.commit", c.typing(display, map[string]any{"text": text}), nil)
}

func (c *Client) typing(display int, p map[string]any) map[string]any {
	if c.Agent() {
		p["display"] = display
	}
	return p
}

// ImeText is the text around the cursor of the focused editor: the whole text with the selection, or only the text
// before and after it when the editor is long.
type ImeText struct {
	Text           string `json:"text"`
	SelectionStart int    `json:"selectionStart"`
	SelectionEnd   int    `json:"selectionEnd"`
	Before         string `json:"before"`
	After          string `json:"after"`
}

// BeforeCursor is the text in front of the cursor, whichever shape the device sent.
func (t ImeText) BeforeCursor() string {
	if t.Before != "" || t.Text == "" {
		return t.Before
	}
	r := []rune(t.Text)
	return string(r[:max(0, min(t.SelectionStart, len(r)))])
}

func (c *Client) ImeText(ctx context.Context, maxChars int) (ImeText, error) {
	var out ImeText
	err := c.Call(ctx, "ime.text", map[string]int{"max": maxChars}, &out)
	return out, err
}

func (c *Client) ImeDelete(ctx context.Context, display, before int) error {
	return c.Call(ctx, "ime.delete", c.typing(display, map[string]any{"before": before}), nil)
}

func (c *Client) ImeAction(ctx context.Context, display int) error {
	return c.Call(ctx, "ime.action", c.typing(display, map[string]any{}), nil)
}

func (c *Client) Tree(ctx context.Context, display *int, compact bool) (Tree, error) {
	p := map[string]any{"compact": compact, "brief": true}
	if display != nil {
		p["display"] = *display
	}
	var out Tree
	err := c.Call(ctx, "ui.tree", p, &out)
	return out, err
}

func (c *Client) Find(ctx context.Context, sel Selector, limit int) ([]Node, error) {
	p := struct {
		Selector
		Limit int `json:"limit,omitempty"`
	}{sel, limit}
	var out struct {
		Matches []Node `json:"matches"`
	}
	err := c.Call(ctx, "ui.find", p, &out)
	return capSlice(out.Matches, 1000), err
}

func (c *Client) Act(ctx context.Context, req ActRequest) (ActResult, error) {
	var out ActResult
	err := c.Call(ctx, "ui.act", req, &out)
	return out, err
}

func (c *Client) Apps(ctx context.Context, includeHidden bool) ([]App, error) {
	var out struct {
		Apps []App `json:"apps"`
	}
	err := c.Call(ctx, "apps.list", map[string]bool{"includeHidden": includeHidden}, &out)
	return capSlice(out.Apps, 2000), err
}

func (c *Client) AppIcon(ctx context.Context, pkg string) ([]byte, error) {
	var out struct {
		PNG []byte `json:"png"`
	}
	err := c.Call(ctx, "apps.icon", map[string]string{"package": pkg}, &out)
	return out.PNG, err
}

// Launch opens an app and lets it run again if it was frozen.
func (c *Client) Launch(ctx context.Context, req LaunchRequest) (string, error) {
	if req.Package != "" {
		c.thaw(ctx, req.Package, req.User)
	}
	var out struct {
		Component string `json:"component"`
	}
	err := c.Call(ctx, "display.launch", req, &out)
	if pkg, _, ok := strings.Cut(out.Component, "/"); ok && err == nil && pkg != req.Package {
		c.thaw(ctx, pkg, req.User)
	}
	return out.Component, err
}

// ClipboardSet replaces the device's primary clip; sensitive marks it as Android's
// EXTRA_IS_SENSITIVE so keyboards and previews hide it.
func (c *Client) ClipboardSet(ctx context.Context, text string, sensitive bool) error {
	return c.Call(ctx, "clipboard.set", map[string]any{"text": text, "sensitive": sensitive}, nil)
}

func (c *Client) ClipboardClear(ctx context.Context) error {
	return c.Call(ctx, "clipboard.clear", nil, nil)
}

func (c *Client) Tasks(ctx context.Context, display *int) ([]Task, error) {
	p := map[string]int{}
	if display != nil {
		p["display"] = *display
	}
	var out struct {
		Tasks []Task `json:"tasks"`
	}
	err := c.Call(ctx, "tasks.list", p, &out)
	return capSlice(out.Tasks, 1000), err
}

func (c *Client) Packages(ctx context.Context, thirdParty bool) ([]Package, error) {
	return c.packages(ctx, map[string]bool{"thirdParty": thirdParty})
}

// AllPackages counts in the apps only an Android profile has, where the phone can tell.
func (c *Client) AllPackages(ctx context.Context, thirdParty bool) ([]Package, error) {
	if !c.Hello().Has(FeaturePackageUsers) {
		return c.Packages(ctx, thirdParty)
	}
	return c.packages(ctx, map[string]bool{"thirdParty": thirdParty, "allUsers": true})
}

func (c *Client) packages(ctx context.Context, p map[string]bool) ([]Package, error) {
	var out struct {
		Packages []Package `json:"packages"`
	}
	err := c.Call(ctx, "packages.list", p, &out)
	ps := capSlice(out.Packages, 5000)
	for i := range ps {
		ps[i].Signers, ps[i].Lineage = cleanSigners(ps[i].Signers), cleanSigners(ps[i].Lineage)
		if ps[i].Users != nil {
			ps[i].Users = storeUsers(ps[i].Users)
		}
	}
	return ps, err
}

func cleanSigners(in []string) []string {
	var out []string
	for _, s := range in {
		if len(out) == 8 {
			break
		}
		if len(s) == 64 && strings.Trim(s, "0123456789abcdef") == "" {
			out = append(out, s)
		}
	}
	return out
}

func (c *Client) Install(ctx context.Context, req InstallRequest) (string, error) {
	if len(req.Uploads) == 0 || len(req.Uploads) > 64 {
		return "", ErrInvalid
	}
	for _, id := range req.Uploads {
		if !ValidUploadID(id) {
			return "", ErrInvalid
		}
	}
	var out struct {
		ID string `json:"id"`
	}
	err := c.Call(ctx, "packages.install", req, &out)
	return out.ID, err
}

func (c *Client) PackageInfo(ctx context.Context, upload string) (PackageInfo, error) {
	if !ValidUploadID(upload) {
		return PackageInfo{}, ErrInvalid
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "packages.info", map[string]string{"upload": upload}, &raw); err != nil {
		return PackageInfo{}, err
	}
	return DecodePackageInfo(raw)
}

func (c *Client) Uninstall(ctx context.Context, pkg string, keepData bool) error {
	return c.Call(ctx, "packages.uninstall", map[string]any{"package": pkg, "keepData": keepData}, nil)
}

// UninstallUser removes an app from one Android profile and leaves it to the others.
func (c *Client) UninstallUser(ctx context.Context, pkg string, user int) error {
	if !ValidPackage(pkg) || user < 1 || user > MaxProfileUser {
		return ErrInvalid
	}
	if !c.Hello().Has(FeaturePackageUsers) {
		return &Error{Code: "unsupported"}
	}
	return c.Call(ctx, "packages.uninstall", map[string]any{"package": pkg, "user": user}, nil)
}

func (c *Client) Uploads(ctx context.Context) ([]UploadEntry, error) {
	var out struct {
		Uploads []UploadEntry `json:"uploads"`
	}
	err := c.Call(ctx, "packages.uploads", nil, &out)
	return capSlice(out.Uploads, 64), err
}

func (c *Client) Discard(ctx context.Context, upload string) error {
	return c.Call(ctx, "packages.discard", map[string]string{"upload": upload}, nil)
}

func (c *Client) Notifications(ctx context.Context) ([]Notification, error) {
	var out struct {
		Notifications []Notification `json:"notifications"`
	}
	err := c.Call(ctx, "notifications.list", nil, &out)
	return slices.DeleteFunc(capSlice(out.Notifications, 500), func(n Notification) bool { return !ValidProfileUser(n.User) }), err
}

// notificationParams names a notification. One of a copy is only known from an image that tells its user.
func (c *Client) notificationParams(key string, user int) (map[string]any, error) {
	p := map[string]any{"key": key}
	if user == 0 {
		return p, nil
	}
	if !ValidProfileUser(user) {
		return nil, ErrInvalid
	}
	if !c.Hello().Has(FeatureNotificationUsers) {
		return nil, &Error{Code: "unsupported", Message: "the device image can't tell the notifications of copies apart"}
	}
	p["user"] = user
	return p, nil
}

func (c *Client) OpenNotification(ctx context.Context, key string, user int) error {
	p, err := c.notificationParams(key, user)
	if err != nil {
		return err
	}
	c.thawPoster(ctx, key)
	return c.Call(ctx, "notifications.open", p, nil)
}

func (c *Client) NotificationAction(ctx context.Context, key string, user, index int, inputs map[string]string) error {
	p, err := c.notificationParams(key, user)
	if err != nil {
		return err
	}
	p["index"] = index
	if len(inputs) > 0 {
		p["inputs"] = inputs
	}
	c.thawPoster(ctx, key)
	return c.Call(ctx, "notifications.action", p, nil)
}

// thawPoster lets the app of a notification run again, since a frozen one would not act on it. Android's key of a
// notification starts with the user and the package.
func (c *Client) thawPoster(ctx context.Context, key string) {
	if p := strings.SplitN(key, "|", 3); len(p) == 3 {
		if user, err := strconv.Atoi(p[0]); err == nil && user >= 0 {
			c.thaw(ctx, p[1], user)
		}
	}
}

func (c *Client) DismissNotification(ctx context.Context, key string, user int) error {
	p, err := c.notificationParams(key, user)
	if err != nil {
		return err
	}
	return c.Call(ctx, "notifications.dismiss", p, nil)
}

// DismissNotifications clears those of every user. An image that tells users apart clears one user at a time.
func (c *Client) DismissNotifications(ctx context.Context) error {
	users := []int{0}
	if c.Hello().Has(FeatureNotificationUsers) {
		list, err := c.Notifications(ctx)
		if err != nil {
			return err
		}
		for _, n := range list {
			if !slices.Contains(users, n.User) {
				users = append(users, n.User)
			}
		}
	}
	var errs []error
	for _, u := range users {
		p := map[string]any{"all": true}
		if u > 0 {
			p["user"] = u
		}
		errs = append(errs, c.Call(ctx, "notifications.dismiss", p, nil))
	}
	return errors.Join(errs...)
}

func (c *Client) State(ctx context.Context) (DeviceState, error) {
	var out DeviceState
	err := c.Call(ctx, "device.state", nil, &out)
	return out, err
}

func (c *Client) SetRotation(ctx context.Context, r Rotation) error {
	v, err := r.param()
	if err != nil {
		return err
	}
	return c.Call(ctx, "device.rotation", map[string]any{"rotation": v}, nil)
}

func (c *Client) SetBattery(ctx context.Context, b Battery) error {
	return c.Call(ctx, "device.battery", b, nil)
}

func (c *Client) ResetBattery(ctx context.Context) error {
	return c.Call(ctx, "device.batteryReset", nil, nil)
}

func (c *Client) SetLocale(ctx context.Context, locales string) error {
	return c.Call(ctx, "device.locale", map[string]string{"locales": locales}, nil)
}

func (c *Client) SetTime(ctx context.Context, timezone string, hour24 *bool) error {
	p := map[string]any{}
	if timezone != "" {
		p["timezone"] = timezone
	}
	if hour24 != nil {
		p["hour24"] = *hour24
	}
	return c.Call(ctx, "device.time", p, nil)
}

func (c *Client) SetTheme(ctx context.Context, t Theme) error {
	return c.Call(ctx, "device.theme", t, nil)
}

func (c *Client) SetNetwork(ctx context.Context, airplane, wifi *bool) error {
	p := map[string]bool{}
	if airplane != nil {
		p["airplane"] = *airplane
	}
	if wifi != nil {
		p["wifi"] = *wifi
	}
	return c.Call(ctx, "device.network", p, nil)
}

func (c *Client) SetLocation(ctx context.Context, l Location) error {
	return c.Call(ctx, "location.set", l, nil)
}

func (c *Client) ClearLocation(ctx context.Context) error {
	return c.Call(ctx, "location.clear", nil, nil)
}

func (c *Client) Sensors(ctx context.Context) ([]Sensor, error) {
	var out struct {
		Sensors []Sensor `json:"sensors"`
	}
	err := c.Call(ctx, "sensors.list", nil, &out)
	return capSlice(out.Sensors, 64), err
}

func (c *Client) Cameras(ctx context.Context) ([]Camera, error) {
	var out struct {
		Cameras []Camera `json:"cameras"`
	}
	err := c.Call(ctx, "camera.status", nil, &out)
	return capSlice(out.Cameras, 8), err
}

func (c *Client) CameraImage(ctx context.Context, camera string, data []byte) error {
	if len(data) == 0 || len(data) > 16<<20 {
		return ErrInvalid
	}
	return c.Call(ctx, "camera.image", map[string]any{"camera": camera, "data": data}, nil)
}

func (c *Client) CameraClear(ctx context.Context, camera string) error {
	return c.Call(ctx, "camera.clear", map[string]string{"camera": camera}, nil)
}

func (c *Client) OpenBrowser(ctx context.Context, display int, url string, newWindow bool, slot ...string) (BrowserWindow, error) {
	req := map[string]any{"display": display, "url": url, "newWindow": newWindow}
	if len(slot) > 0 && slot[0] != "" {
		if !ValidBrowserSlot(slot[0]) {
			return BrowserWindow{}, ErrInvalid
		}
		req["slot"] = slot[0]
	}
	var out BrowserWindow
	err := c.Call(ctx, "browser.open", req, &out)
	return out, err
}

func (c *Client) CloseBrowser(ctx context.Context, display int) error {
	return c.Call(ctx, "browser.close", map[string]int{"display": display}, nil)
}

func (c *Client) Browsers(ctx context.Context) ([]BrowserWindow, error) {
	var out struct {
		Windows []BrowserWindow `json:"windows"`
	}
	err := c.Call(ctx, "browser.list", nil, &out)
	return capSlice(out.Windows, 64), err
}

func capSlice[T any](s []T, n int) []T {
	if len(s) > n {
		return s[:n]
	}
	if s == nil {
		return []T{}
	}
	return s
}

const (
	// FeatureNotificationUsers: a notification names the user whose copy posted it, and every call about one takes it.
	FeatureNotificationUsers = "notificationUsers"

	MaxNotificationMessages = 50
	MaxNotificationActions  = 8
)

// Target is the app that posted it, with the profile of a copy.
func (n Notification) Target() string { return FormatAppTarget(n.Package, n.User) }

func DecodeNotification(data []byte) (Notification, error) {
	var n Notification
	if len(data) > DefaultMaxLine || json.Unmarshal(data, &n) != nil || n.Key == "" || !ValidProfileUser(n.User) {
		return Notification{}, ErrProtocol
	}
	if len(n.Messages) > MaxNotificationMessages {
		n.Messages = n.Messages[len(n.Messages)-MaxNotificationMessages:]
	}
	n.Actions = capSlice(n.Actions, MaxNotificationActions)
	return n, nil
}

const maxNotificationKey = 1024

// DecodeNotificationRemoved reads the key of a notification.removed event.
func DecodeNotificationRemoved(data []byte) (string, error) {
	var r struct {
		Key string `json:"key"`
	}
	if len(data) > 4096 || json.Unmarshal(data, &r) != nil || r.Key == "" || len(r.Key) > maxNotificationKey {
		return "", ErrProtocol
	}
	return r.Key, nil
}

func DecodePackageOutcome(data []byte) (PackageOutcome, error) {
	var o PackageOutcome
	if len(data) > 1<<20 || json.Unmarshal(data, &o) != nil || o.ID == "" {
		return PackageOutcome{}, ErrProtocol
	}
	return o, nil
}

func (s *Selector) Validate() error { return s.validate(0) }

func (s *Selector) validate(depth int) error {
	if s == nil {
		return nil
	}
	if depth > 3 {
		return ErrInvalid
	}
	positional := 0
	for _, p := range []*Selector{s.Near, s.Above, s.Below, s.LeftOf, s.RightOf} {
		if p != nil {
			positional++
		}
	}
	if positional > 1 {
		return ErrInvalid
	}
	for _, n := range []*Selector{s.Has, s.Inside, s.Near, s.Above, s.Below, s.LeftOf, s.RightOf} {
		if err := n.validate(depth + 1); err != nil {
			return err
		}
	}
	return nil
}

type Isolation struct {
	Applied      bool     `json:"applied"`
	Error        string   `json:"error,omitempty"`
	Ports        []int    `json:"ports"`
	ExtraPorts   []int    `json:"extraPorts"`
	ExtraSubnets []string `json:"extraSubnets"`
}

func (c *Client) IsolationSet(ctx context.Context, ports []int, subnets []string) (Isolation, error) {
	if len(ports) > 64 || len(subnets) > 32 {
		return Isolation{}, ErrInvalid
	}
	for _, p := range ports {
		if p < 1 || p > 65535 {
			return Isolation{}, ErrInvalid
		}
	}
	params := map[string]any{"ports": ports}
	if subnets != nil {
		params["subnets"] = subnets
	}
	var out Isolation
	err := c.Call(ctx, "net.isolation.set", params, &out)
	return out, err
}
