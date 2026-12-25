package deviceapi

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	FeatureUIBridge = "uiBridge"
	FeatureA11yMode = "a11yMode"
	// FeatureAgentCalls: the phone tells the calls of agents (ForAgent) from the owner's.
	FeatureAgentCalls = "agentCalls"
	// FeatureReadingModes: the phone knows hidden, visible and off; an older one has only its service, on or off.
	FeatureReadingModes = "readingModes"

	EventUISnapshot   = "ui.snapshot"
	EventUIDelta      = "ui.delta"
	EventUIAnnounce   = "ui.announce"
	EventUIFocus      = "ui.focus"
	EventUIPaneTitle  = "ui.paneTitle"
	EventA11yChanged  = "a11y.changed"
	MaxBridgeNodes    = 5000
	MaxBridgeWindows  = 64
	maxBridgeEvent    = 16 << 20
	maxBridgeSmall    = 64 << 10
	maxBridgeText     = 4096
	maxBridgeActions  = 64
	maxBridgeCustom   = 32
	maxBridgeChildren = 2000
	maxNodeID         = 128
	MaxA11yPackages   = 500
)

var (
	A11yModes     = []string{"hidden", "visible", "off", "device", "apps"}
	GlobalActions = []string{"back", "home", "recents", "notifications", "quickSettings", "powerDialog", "lockScreen"}
	BridgeActions = []string{
		"click", "longClick", "tap", "setText", "clear", "focus", "showOnScreen", "scrollForward", "scrollBackward",
		"accessibilityFocus", "clearAccessibilityFocus", "select", "expand", "collapse", "dismiss", "copy", "cut", "paste",
		"contextClick", "imeEnter", "setProgress", "custom",
	}
)

type BridgeRange struct {
	Type    string   `json:"type"`
	Min     *float64 `json:"min,omitempty"`
	Max     *float64 `json:"max,omitempty"`
	Current *float64 `json:"current,omitempty"`
}

type BridgeCollection struct {
	Rows          int    `json:"rows"`
	Columns       int    `json:"columns"`
	SelectionMode string `json:"selectionMode,omitempty"`
	ItemCount     *int   `json:"itemCount,omitempty"`
}

type BridgeCollectionItem struct {
	Row      int  `json:"row"`
	Column   int  `json:"column"`
	Heading  bool `json:"heading,omitempty"`
	Selected bool `json:"selected,omitempty"`
}

type BridgeCustomAction struct {
	ID    int    `json:"id"`
	Label string `json:"label,omitempty"`
}

// BridgeNode is one node of a ui.subscribe stream (feature uiBridge): flat, with its window, parent and children.
type BridgeNode struct {
	NodeID                  string                `json:"nodeId"`
	WindowID                int                   `json:"windowId"`
	Parent                  string                `json:"parent,omitempty"`
	ChildIDs                []string              `json:"childIds,omitempty"`
	Role                    string                `json:"role,omitempty"`
	Class                   string                `json:"class,omitempty"`
	Name                    string                `json:"name,omitempty"`
	Text                    string                `json:"text,omitempty"`
	Desc                    string                `json:"desc,omitempty"`
	Hint                    string                `json:"hint,omitempty"`
	ViewID                  string                `json:"id,omitempty"`
	Package                 string                `json:"package,omitempty"`
	Bounds                  []int                 `json:"bounds,omitempty"`
	Clickable               bool                  `json:"clickable,omitempty"`
	LongClickable           bool                  `json:"longClickable,omitempty"`
	Checked                 *bool                 `json:"checked,omitempty"`
	Enabled                 *bool                 `json:"enabled,omitempty"`
	Visible                 *bool                 `json:"visible,omitempty"`
	Focused                 bool                  `json:"focused,omitempty"`
	Selected                bool                  `json:"selected,omitempty"`
	Scrollable              bool                  `json:"scrollable,omitempty"`
	Editable                bool                  `json:"editable,omitempty"`
	Password                bool                  `json:"password,omitempty"`
	TextLength              *int                  `json:"textLength,omitempty"`
	Actions                 []string              `json:"actions,omitempty"`
	CustomActions           []BridgeCustomAction  `json:"customActions,omitempty"`
	StateDescription        string                `json:"stateDescription,omitempty"`
	SupplementalDescription string                `json:"supplementalDescription,omitempty"`
	Tooltip                 string                `json:"tooltip,omitempty"`
	PaneTitle               string                `json:"paneTitle,omitempty"`
	Heading                 bool                  `json:"heading,omitempty"`
	Invalid                 bool                  `json:"invalid,omitempty"`
	Error                   string                `json:"error,omitempty"`
	LiveRegion              string                `json:"liveRegion,omitempty"`
	InputType               string                `json:"inputType,omitempty"`
	MultiLine               bool                  `json:"multiLine,omitempty"`
	Required                bool                  `json:"required,omitempty"`
	Expanded                *bool                 `json:"expanded,omitempty"`
	CheckedState            string                `json:"checkedState,omitempty"`
	AccessibilityFocused    bool                  `json:"accessibilityFocused,omitempty"`
	Important               *bool                 `json:"important,omitempty"`
	Range                   *BridgeRange          `json:"range,omitempty"`
	Collection              *BridgeCollection     `json:"collection,omitempty"`
	CollectionItem          *BridgeCollectionItem `json:"collectionItem,omitempty"`
}

type UIPause struct {
	Reason  string `json:"reason"`
	Package string `json:"package,omitempty"`
}

type UISnapshot struct {
	Display   int          `json:"display"`
	Seq       int64        `json:"seq"`
	Windows   []Window     `json:"windows"`
	Nodes     []BridgeNode `json:"nodes"`
	Truncated bool         `json:"truncated"`
	Paused    *UIPause     `json:"paused,omitempty"`
}

type UIDelta struct {
	Display   int          `json:"display"`
	Seq       int64        `json:"seq"`
	Windows   []Window     `json:"windows,omitempty"`
	Added     []BridgeNode `json:"added"`
	Removed   []string     `json:"removed"`
	Changed   []BridgeNode `json:"changed"`
	Truncated bool         `json:"truncated"`
}

type UIAnnounce struct {
	Display    int    `json:"display"`
	Kind       string `json:"kind"`
	Politeness string `json:"politeness"`
	Text       string `json:"text"`
	NodeID     string `json:"nodeId,omitempty"`
	Package    string `json:"package,omitempty"`
}

type UIFocus struct {
	Display int    `json:"display"`
	Kind    string `json:"kind"`
	NodeID  string `json:"nodeId"`
}

type UIPaneTitle struct {
	Display int    `json:"display"`
	Change  string `json:"change"`
	Title   string `json:"title"`
	Package string `json:"package,omitempty"`
}

type UISubscribed struct {
	Displays   []int    `json:"displays"`
	ThrottleMs int      `json:"throttleMs,omitempty"`
	Paused     *UIPause `json:"paused,omitempty"`
	LeaseMs    int      `json:"leaseMs,omitempty"`
}

type A11yState struct {
	Mode            string   `json:"mode"`
	Packages        []string `json:"packages"`
	ExcludePackages []string `json:"excludePackages"`
	Bridge          bool     `json:"bridge"`
	Service         bool     `json:"service"`
	Reason          string   `json:"reason,omitempty"`
	Package         string   `json:"package,omitempty"`
}

type A11yConfig struct {
	Mode            string    `json:"mode,omitempty"`
	Packages        *[]string `json:"packages,omitempty"`
	ExcludePackages *[]string `json:"excludePackages,omitempty"`
}

// BridgeAct names an element by nodeId (feature uiBridge) or by ref, for the screen reader mirror.
type BridgeAct struct {
	Ref      string   `json:"ref,omitempty"`
	NodeID   string   `json:"nodeId,omitempty"`
	Action   string   `json:"action"`
	Value    string   `json:"value,omitempty"`
	Progress *float64 `json:"progress,omitempty"`
	CustomID *int     `json:"customId,omitempty"`
}

func ValidNodeID(s string) bool {
	if s == "" || len(s) > maxNodeID {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && !strings.ContainsRune(":~._-", rune(c)) {
			return false
		}
	}
	return true
}

func (a BridgeAct) Validate() error {
	if (a.Ref == "") == (a.NodeID == "") || len(a.Ref) > 256 || (a.NodeID != "" && !ValidNodeID(a.NodeID)) {
		return ErrInvalid
	}
	if !slices.Contains(BridgeActions, a.Action) || len(a.Value) > 65536 || !utf8.ValidString(a.Value) {
		return ErrInvalid
	}
	if (a.Action == "setProgress") != (a.Progress != nil) || (a.Action == "custom") != (a.CustomID != nil) {
		return ErrInvalid
	}
	return nil
}

func (c *Client) BridgeAct(ctx context.Context, a BridgeAct) (ActResult, error) {
	if err := a.Validate(); err != nil {
		return ActResult{}, err
	}
	var out ActResult
	err := c.Call(ctx, "ui.act", a, &out)
	return out, err
}

func (c *Client) UISubscribe(ctx context.Context, display int, on bool, throttleMs int) (UISubscribed, error) {
	return c.uiSubscribe(ctx, display, on, false, throttleMs)
}

// UIRenew extends a subscription's lease; a phone that no longer holds it subscribes again and sends a snapshot.
func (c *Client) UIRenew(ctx context.Context, display int, throttleMs int) (UISubscribed, error) {
	return c.uiSubscribe(ctx, display, true, true, throttleMs)
}

func (c *Client) uiSubscribe(ctx context.Context, display int, on, renew bool, throttleMs int) (UISubscribed, error) {
	if display < 0 || display > MaxDisplayID {
		return UISubscribed{}, ErrInvalid
	}
	p := map[string]any{"display": display, "on": on}
	if renew {
		p["renew"] = true
	}
	if throttleMs > 0 {
		p["throttleMs"] = min(max(throttleMs, 100), 300)
	}
	var out UISubscribed
	err := c.Call(ctx, "ui.subscribe", p, &out)
	out.Displays = capSlice(out.Displays, MaxBridgeWindows)
	out.LeaseMs = min(max(out.LeaseMs, 0), 600_000)
	if out.Paused != nil {
		out.Paused = cleanPause(*out.Paused)
	}
	return out, err
}

func (c *Client) UIGlobal(ctx context.Context, action string, display int) (string, error) {
	if !slices.Contains(GlobalActions, action) || display < 0 || display > MaxDisplayID {
		return "", ErrInvalid
	}
	var out struct {
		Via string `json:"via"`
	}
	err := c.Call(ctx, "ui.global", map[string]any{"action": action, "display": display}, &out)
	return out.Via, err
}

func (c *Client) A11yState(ctx context.Context) (A11yState, error) {
	raw, err := c.callRaw(ctx, "a11y.state", nil)
	if err != nil {
		return A11yState{}, err
	}
	return DecodeA11yState(raw)
}

func (c *Client) A11ySet(ctx context.Context, cfg A11yConfig) (A11yState, error) {
	if cfg.Mode != "" && !slices.Contains(A11yModes, cfg.Mode) {
		return A11yState{}, ErrInvalid
	}
	for _, l := range []*[]string{cfg.Packages, cfg.ExcludePackages} {
		if l == nil {
			continue
		}
		if len(*l) > MaxA11yPackages || slices.ContainsFunc(*l, func(p string) bool { return !ValidPackage(p) }) {
			return A11yState{}, ErrInvalid
		}
		if *l == nil {
			*l = []string{}
		}
	}
	raw, err := c.callRaw(ctx, "a11y.set", cfg)
	if err != nil {
		return A11yState{}, err
	}
	return DecodeA11yState(raw)
}

func DecodeA11yState(data []byte) (A11yState, error) {
	var s A11yState
	if len(data) > maxBridgeSmall || json.Unmarshal(data, &s) != nil || !slices.Contains(A11yModes, s.Mode) {
		return A11yState{}, ErrProtocol
	}
	s.Packages = a11yPackages(s.Packages)
	s.ExcludePackages = a11yPackages(s.ExcludePackages)
	if !slices.Contains([]string{"", "hidden", "off", "excluded", "notListed"}, s.Reason) {
		s.Reason = ""
	}
	if !ValidPackage(s.Package) {
		s.Package = ""
	}
	return s, nil
}

func a11yPackages(in []string) []string {
	out := []string{}
	for _, p := range capSlice(in, MaxA11yPackages) {
		if ValidPackage(p) && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

func cleanPause(p UIPause) *UIPause {
	if p.Reason != "excluded" && p.Reason != "off" {
		p.Reason = "excluded"
	}
	if !ValidPackage(p.Package) {
		p.Package = ""
	}
	return &p
}

func DecodeUISnapshot(data []byte) (UISnapshot, error) {
	var s UISnapshot
	if len(data) > maxBridgeEvent || json.Unmarshal(data, &s) != nil || s.Display < 0 || s.Display > MaxDisplayID || s.Seq < 0 {
		return UISnapshot{}, ErrProtocol
	}
	s.Windows = cleanWindows(s.Windows)
	s.Nodes, s.Truncated = cleanBridgeNodes(s.Nodes, s.Truncated)
	if s.Paused != nil {
		s.Paused = cleanPause(*s.Paused)
		s.Windows, s.Nodes = []Window{}, []BridgeNode{}
	}
	return s, nil
}

func DecodeUIDelta(data []byte) (UIDelta, error) {
	var d UIDelta
	if len(data) > maxBridgeEvent || json.Unmarshal(data, &d) != nil || d.Display < 0 || d.Display > MaxDisplayID || d.Seq < 0 {
		return UIDelta{}, ErrProtocol
	}
	if d.Windows != nil {
		d.Windows = cleanWindows(d.Windows)
	}
	d.Added, d.Truncated = cleanBridgeNodes(d.Added, d.Truncated)
	d.Changed, d.Truncated = cleanBridgeNodes(d.Changed, d.Truncated)
	removed := []string{}
	for _, id := range capSlice(d.Removed, MaxBridgeNodes) {
		if ValidNodeID(id) {
			removed = append(removed, id)
		}
	}
	d.Removed = removed
	return d, nil
}

func DecodeUIAnnounce(data []byte) (UIAnnounce, error) {
	var a UIAnnounce
	if len(data) > maxBridgeSmall || json.Unmarshal(data, &a) != nil || a.Display < 0 || a.Display > MaxDisplayID {
		return UIAnnounce{}, ErrProtocol
	}
	if !slices.Contains([]string{"announcement", "liveRegion", "toast"}, a.Kind) {
		return UIAnnounce{}, ErrProtocol
	}
	if a.Politeness != "assertive" {
		a.Politeness = "polite"
	}
	a.Text = truncate(a.Text, maxBridgeText)
	if !ValidNodeID(a.NodeID) {
		a.NodeID = ""
	}
	if !ValidPackage(a.Package) {
		a.Package = ""
	}
	return a, nil
}

func DecodeUIFocus(data []byte) (UIFocus, error) {
	var f UIFocus
	if len(data) > maxBridgeEvent || json.Unmarshal(data, &f) != nil || f.Display < 0 || f.Display > MaxDisplayID ||
		(f.Kind != "input" && f.Kind != "accessibility") || !ValidNodeID(f.NodeID) {
		return UIFocus{}, ErrProtocol
	}
	return f, nil
}

func DecodeUIPaneTitle(data []byte) (UIPaneTitle, error) {
	var p UIPaneTitle
	if len(data) > maxBridgeSmall || json.Unmarshal(data, &p) != nil || p.Display < 0 || p.Display > MaxDisplayID ||
		!slices.Contains([]string{"appeared", "disappeared", "title"}, p.Change) {
		return UIPaneTitle{}, ErrProtocol
	}
	p.Title = truncate(p.Title, maxBridgeText)
	if !ValidPackage(p.Package) {
		p.Package = ""
	}
	return p, nil
}

func cleanWindows(in []Window) []Window {
	out := []Window{}
	for _, w := range capSlice(in, MaxBridgeWindows) {
		if w.WindowID < 0 || w.Display < 0 || w.Display > MaxDisplayID {
			continue
		}
		w.Title = truncate(w.Title, maxBridgeText)
		w.Type = truncate(w.Type, 64)
		if !ValidPackage(w.Package) {
			w.Package = ""
		}
		if len(w.Bounds) != 4 {
			w.Bounds = nil
		}
		w.Nodes = nil
		out = append(out, w)
	}
	return out
}

func cleanBridgeNodes(in []BridgeNode, truncated bool) ([]BridgeNode, bool) {
	if len(in) > MaxBridgeNodes {
		in, truncated = in[:MaxBridgeNodes], true
	}
	out := make([]BridgeNode, 0, len(in))
	for _, n := range in {
		if !ValidNodeID(n.NodeID) || n.WindowID < 0 || (n.Parent != "" && !ValidNodeID(n.Parent)) {
			continue
		}
		out = append(out, cleanBridgeNode(n))
	}
	return out, truncated
}

func cleanBridgeNode(n BridgeNode) BridgeNode {
	for _, s := range []*string{&n.Role, &n.Class, &n.InputType, &n.CheckedState, &n.LiveRegion} {
		*s = truncate(*s, 64)
	}
	n.ViewID = truncate(n.ViewID, 256)
	for _, s := range []*string{&n.Name, &n.Text, &n.Desc, &n.Hint, &n.StateDescription, &n.SupplementalDescription, &n.Tooltip, &n.PaneTitle, &n.Error} {
		*s = truncate(*s, maxBridgeText)
	}
	if !ValidPackage(n.Package) {
		n.Package = ""
	}
	if len(n.Bounds) != 4 {
		n.Bounds = nil
	}
	kids := n.ChildIDs[:0:0]
	for _, id := range capSlice(n.ChildIDs, maxBridgeChildren) {
		if ValidNodeID(id) {
			kids = append(kids, id)
		}
	}
	n.ChildIDs = kids
	acts := []string{}
	for _, a := range capSlice(n.Actions, maxBridgeActions) {
		if len(a) <= 32 && !slices.Contains(acts, a) {
			acts = append(acts, a)
		}
	}
	n.Actions = acts
	custom := []BridgeCustomAction{}
	for _, a := range capSlice(n.CustomActions, maxBridgeCustom) {
		a.Label = truncate(a.Label, 256)
		custom = append(custom, a)
	}
	n.CustomActions = custom
	if n.Password || n.InputType == "password" || n.InputType == "numberPassword" {
		n.Password, n.Text = true, ""
	}
	if n.TextLength != nil && (*n.TextLength < 0 || *n.TextLength > 1<<20) {
		n.TextLength = nil
	}
	return n
}

// Capture is the screen cut to one element, PNG.
type Capture struct {
	Bounds []int  `json:"bounds"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	PNG    []byte `json:"png"`
}

// MaxCapture is the most a picture of one element may weigh.
const MaxCapture = 4 << 20

// Capture cuts the screen to the element a bridge id or a ref names, its longer side at most maxSize.
func (c *Client) Capture(ctx context.Context, bridge bool, id string, maxSize int) (Capture, error) {
	if !ValidNodeID(id) || maxSize <= 0 || maxSize > 4096 {
		return Capture{}, ErrInvalid
	}
	p := map[string]any{"maxSize": maxSize}
	if bridge {
		p["nodeId"] = id
	} else {
		p["ref"] = id
	}
	var out Capture
	err := c.Call(ctx, "ui.capture", p, &out)
	if err == nil && (len(out.PNG) == 0 || len(out.PNG) > MaxCapture) {
		err = ErrProtocol
	}
	return out, err
}
