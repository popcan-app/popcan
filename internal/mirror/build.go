package mirror

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/textcap"
)

// Labels names an app by its package; an empty answer leaves the package.
type Labels func(pkg string) string

// Excluded says whether an app's package is one the bridge stays off for.
type Excluded func(pkg string) bool

type builder struct {
	count     int
	truncated bool
	seen      map[string]int
}

// FromTree builds the mirror of one display from ui.tree, where refs name the nodes.
func FromTree(t deviceapi.Tree, display int, labels Labels, excluded Excluded) Screen {
	var ws []deviceapi.Window
	roots := map[int][]*src{}
	for _, w := range t.Windows {
		if w.Display != display {
			continue
		}
		ws = append(ws, w)
		for _, n := range w.Nodes {
			roots[w.WindowID] = append(roots[w.WindowID], fromNode(n, w.WindowID, 0))
		}
	}
	return build(ws, roots, t.Truncated, labels, excluded)
}

func fromNode(n deviceapi.Node, window, depth int) *src {
	s := &src{
		NodeID: n.Ref, WindowID: window, ViewID: n.ID, Role: n.Role, Class: n.Class, Name: n.Name, Text: n.Text, Desc: n.Desc, Hint: n.Hint,
		Package: n.Package, Bounds: n.Bounds, Clickable: n.Clickable, LongClickable: n.LongClickable, Checked: n.Checked,
		Enabled: n.Enabled, Visible: n.Visible, Focused: n.Focused, Selected: n.Selected, Scrollable: n.Scrollable,
		Editable: n.Editable, Password: n.Password,
	}
	if s.Password {
		if s.Name == s.Text {
			s.Name = ""
		}
		s.Text = ""
	}
	if depth < maxDepth {
		for _, k := range n.Children {
			s.kids = append(s.kids, fromNode(k, window, depth+1))
		}
	}
	return s
}

func build(ws []deviceapi.Window, roots map[int][]*src, truncated bool, labels Labels, excluded Excluded) Screen {
	out := Screen{Windows: []Window{}, Truncated: truncated}
	main := mainWindow(ws)
	for _, w := range ws {
		if w.Type == "application" && w.Package != "" && excluded != nil && excluded(w.Package) {
			return Screen{Windows: []Window{}, Paused: "excluded", Package: w.Package}
		}
	}
	b := &builder{}
	for _, w := range order(ws, main) {
		kind := windowKind(w, main)
		if kind == "" {
			continue
		}
		mw := Window{ID: "w" + strconv.Itoa(w.WindowID), Kind: kind, Title: textcap.Line(w.Title, maxWindow), Nodes: []Node{}}
		b.seen = map[string]int{}
		if w.Package != "" {
			mw.App, mw.Package = w.Package, w.Package
			if labels != nil {
				if l := textcap.Line(labels(w.Package), maxWindow); l != "" {
					mw.App = l
				}
			}
		}
		if w.WindowID == main {
			out.Package = w.Package
		}
		for _, r := range roots[w.WindowID] {
			mw.Nodes = append(mw.Nodes, b.node(r, 0)...)
		}
		if len(mw.Nodes) > 0 || kind != "system" {
			out.Windows = append(out.Windows, mw)
		}
	}
	out.Truncated = out.Truncated || b.truncated
	return out
}

func mainWindow(ws []deviceapi.Window) int {
	best, area := -1, -1
	for _, w := range ws {
		if w.Type != "application" {
			continue
		}
		a := 0
		if len(w.Bounds) == 4 {
			a = (w.Bounds[2] - w.Bounds[0]) * (w.Bounds[3] - w.Bounds[1])
		}
		if a > area || (a == area && w.Layer < layerOf(ws, best)) {
			best, area = w.WindowID, a
		}
	}
	return best
}

func layerOf(ws []deviceapi.Window, id int) int {
	for _, w := range ws {
		if w.WindowID == id {
			return w.Layer
		}
	}
	return 0
}

func windowKind(w deviceapi.Window, main int) string {
	switch w.Type {
	case "application":
		if w.WindowID == main {
			return "app"
		}
		return "dialog"
	case "input_method":
		return "keyboard"
	case "system", "accessibility_overlay":
		return "system"
	}
	return ""
}

func order(ws []deviceapi.Window, main int) []deviceapi.Window {
	rank := map[string]int{"app": 0, "dialog": 1, "keyboard": 2, "system": 3}
	out := slices.Clone(ws)
	slices.SortStableFunc(out, func(a, b deviceapi.Window) int {
		if c := cmp.Compare(rank[windowKind(a, main)], rank[windowKind(b, main)]); c != 0 {
			return c
		}
		return cmp.Compare(a.Layer, b.Layer)
	})
	return out
}

func (b *builder) node(s *src, depth int) []Node {
	if s.Visible != nil && !*s.Visible {
		return nil
	}
	if b.count >= MaxNodes {
		b.truncated = true
		return nil
	}
	b.count++
	var kids []Node
	if depth < maxDepth {
		for _, k := range s.kids {
			kids = append(kids, b.node(k, depth+1)...)
		}
	}
	role := RoleOf(s.BridgeNode, len(s.kids) > 0)
	n := Node{ID: s.NodeID, Role: role, Name: NameOf(s.BridgeNode)}
	if isLeaf(role) && n.Name == "" {
		n.Name = textcap.Line(folded(kids), maxName)
	}
	drop := role == "" || (n.Name == "" && slices.Contains([]string{"group", "text", "heading", "image"}, role))
	if drop {
		b.count--
		return kids
	}
	if !isLeaf(role) {
		n.Children = kids
	}
	n.Key = b.key(s, role, n.Name)
	fill(&n, s)
	return []Node{n}
}

// key names an element the same way on the next screen and after an update of its app: by its view id, else by its
// role and name, else by where it is. A second element with the same key in the window gets a number.
func (b *builder) key(s *src, role, name string) string {
	k := ""
	switch v := textcap.Line(s.ViewID, 200); {
	case v != "":
		k = "v:" + v
	case name != "":
		k = "t:" + role + ":" + name
	case len(s.Bounds) == 4:
		k = "b:" + strconv.Itoa(s.Bounds[0]) + "," + strconv.Itoa(s.Bounds[1]) + "," + strconv.Itoa(s.Bounds[2]) + "," + strconv.Itoa(s.Bounds[3])
	default:
		return ""
	}
	if b.seen == nil {
		b.seen = map[string]int{}
	}
	b.seen[k]++
	if n := b.seen[k]; n > 1 {
		k += "#" + strconv.Itoa(n)
	}
	return k
}

func folded(ns []Node) string {
	var parts []string
	for _, n := range ns {
		if n.Name != "" {
			parts = append(parts, n.Name)
		} else if t := folded(n.Children); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " ")
}

// RoleOf maps a device node to one of the mirror's roles; "" drops the node and keeps its children.
func RoleOf(n deviceapi.BridgeNode, hasKids bool) string {
	r := strings.ToLower(n.Role)
	switch {
	case n.PaneTitle != "" && hasKids:
		return "pane"
	case n.Heading || r == "heading":
		return "heading"
	case n.Editable || r == "textbox" || r == "searchbox":
		return "textbox"
	case n.Range != nil && (r == "slider" || slices.Contains(n.Actions, "setProgress")):
		return "slider"
	case n.Range != nil || r == "progressbar":
		return "progressbar"
	}
	switch r {
	case "button", "link", "checkbox", "switch", "radio", "slider", "tab", "image", "list", "listitem", "tablist":
		return r
	case "combobox", "menuitem", "option", "popupbutton", "togglebutton":
		if r == "option" && !n.Clickable {
			return "listitem"
		}
		return "button"
	}
	switch {
	case n.Checked != nil || n.CheckedState != "":
		cls := n.Class[strings.LastIndexByte(n.Class, '.')+1:]
		switch {
		case strings.Contains(cls, "Switch") || strings.Contains(cls, "Toggle"):
			return "switch"
		case strings.Contains(cls, "Radio"):
			return "radio"
		}
		return "checkbox"
	case n.Collection != nil:
		return "list"
	case n.CollectionItem != nil:
		return "listitem"
	case n.Clickable:
		return "button"
	case r == "text" || (!hasKids && n.Text != ""):
		return "text"
	case hasKids:
		return "group"
	}
	return ""
}

// NameOf is the node's accessible name, cleaned; a password field is named but never by its text.
func NameOf(n deviceapi.BridgeNode) string {
	field := n.Editable || n.Password
	name := n.Name
	if name == "" && !field {
		name = n.Text
	}
	if name == "" {
		name = n.Desc
	}
	if name == "" && field {
		name = n.Hint
	}
	if name == "" {
		name = n.PaneTitle
	}
	return textcap.Line(name, maxName)
}

func fill(n *Node, s *src) {
	d := s.BridgeNode
	if len(d.Bounds) == 4 {
		n.Bounds = slices.Clone(d.Bounds)
	}
	switch {
	case d.SupplementalDescription != "":
		n.Description = textcap.Line(d.SupplementalDescription, maxName)
	case d.Tooltip != "" && d.Tooltip != d.Name:
		n.Description = textcap.Line(d.Tooltip, maxName)
	case d.Desc != "" && textcap.Line(d.Desc, maxName) != n.Name:
		n.Description = textcap.Line(d.Desc, maxName)
	case d.Hint != "" && n.Role != "textbox" && textcap.Line(d.Hint, maxName) != n.Name:
		n.Description = textcap.Line(d.Hint, maxName)
	}
	n.State = textcap.Line(d.StateDescription, maxName)
	if n.Role == "textbox" {
		if d.Password {
			n.Password, n.TextLength = true, d.TextLength
		} else if d.Text != "" && textcap.Line(d.Text, maxName) != n.Name {
			n.Value = textcap.Clean(d.Text, maxValue)
		}
		if h := textcap.Line(d.Hint, maxName); h != "" && h != n.Name {
			n.Placeholder = h
		}
		n.MultiLine = d.MultiLine || d.InputType == "longMessage"
	}
	switch d.CheckedState {
	case "mixed":
		n.Checked = "mixed"
	case "true":
		n.Checked = true
	case "false":
		n.Checked = false
	default:
		if d.Checked != nil && slices.Contains([]string{"checkbox", "switch", "radio"}, n.Role) {
			n.Checked = *d.Checked
		}
	}
	n.Selected = d.Selected || (d.CollectionItem != nil && d.CollectionItem.Selected)
	if d.Expanded != nil {
		e := *d.Expanded
		n.Expanded = &e
	}
	n.Disabled = d.Enabled != nil && !*d.Enabled
	n.Required, n.Invalid = d.Required, d.Invalid
	if d.Invalid {
		n.Error = textcap.Line(d.Error, maxName)
	}
	if r := d.Range; r != nil && (n.Role == "slider" || n.Role == "progressbar") {
		lo, hi := 0.0, 100.0
		if r.Min != nil {
			lo = *r.Min
		}
		if r.Max != nil {
			hi = *r.Max
		}
		if r.Current != nil && hi > lo {
			n.Range = &Range{Min: lo, Max: hi, Value: min(max(*r.Current, lo), hi)}
		}
	}
	if it := d.CollectionItem; it != nil && it.Row >= 0 && it.Column >= 0 {
		n.PosInSet = it.Row + 1
		if it.Row == 0 && it.Column > 0 {
			n.PosInSet = it.Column + 1
		}
	}
	n.Actions = menuActions(d)
	for _, a := range d.CustomActions {
		if l := textcap.Line(a.Label, maxName); l != "" {
			n.CustomActions = append(n.CustomActions, CustomAction{ID: a.ID, Label: l})
		}
	}
	if c := s.collectionSize(); c > 0 {
		for i := range n.Children {
			if n.Children[i].PosInSet > 0 {
				n.Children[i].SetSize = c
			}
		}
	}
}

func (s *src) collectionSize() int {
	c := s.Collection
	if c == nil {
		return 0
	}
	if c.ItemCount != nil && *c.ItemCount > 0 {
		return *c.ItemCount
	}
	if c.Columns <= 1 {
		return max(c.Rows, 0)
	}
	if c.Rows <= 1 {
		return max(c.Columns, 0)
	}
	return 0
}

func menuActions(d deviceapi.BridgeNode) []string {
	var out []string
	for _, a := range MenuActions {
		has := slices.Contains(d.Actions, a)
		if len(d.Actions) == 0 {
			has = (a == "longClick" && d.LongClickable) || ((a == "scrollForward" || a == "scrollBackward") && d.Scrollable)
		}
		if has {
			out = append(out, a)
		}
	}
	return out
}
