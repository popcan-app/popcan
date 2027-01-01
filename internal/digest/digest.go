package digest

import (
	"fmt"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
	"github.com/popcan-app/popcan/internal/work"
)

type Mode string

const (
	None  Mode = "none"
	Brief Mode = "brief"
	Full  Mode = "full"

	BriefMax = 2500
	FullMax  = 8000

	maxScreen = 400
	maxPlaces = 5000
	maxShapes = 512
	maxGiven  = 6
	// minChanged is how many changes of a small screen are told before it is given whole again.
	minChanged = 12
	MaxFlows   = 64
)

func ParseMode(s string) (Mode, bool) {
	switch m := Mode(s); m {
	case None, Brief, Full:
		return m, true
	}
	return "", false
}

type limits struct {
	max, nodes, endpoints int
}

func (m Mode) limits() limits {
	if m == Full {
		return limits{FullMax, 0, 24}
	}
	return limits{BriefMax, 12, 10}
}

// Cursor is what a work's caller has been shown: the last screen, the last flow and the
// endpoint shapes already printed. It lives with the work, so MCP clients keep it
// between calls by passing their work id.
type Cursor struct {
	mu     sync.Mutex
	mode   Mode
	flow   uint64
	pkg    string
	screen []string
	seen   bool
	shapes map[string]string
	// shown is the whole tree the caller has before it now, screens what it was given before.
	shown   string
	screens []*given
	last    int
}

func Of(w *work.Work) *Cursor {
	return w.Attached(func() any { return &Cursor{shapes: map[string]string{}} }).(*Cursor)
}

func (c *Cursor) SetMode(m Mode) {
	c.mu.Lock()
	c.mode = m
	c.mu.Unlock()
}

// Mode is the work's default level, brief unless set.
func (c *Cursor) Mode() Mode {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.mode == "" {
		return Brief
	}
	return c.mode
}

// After is the id of the last flow already reported.
func (c *Cursor) After() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.flow
}

type Input struct {
	Settled time.Duration
	Display int
	Work    string
	Tree    *agenttools.UINode
	// Whole stands for everything on the screen, empty when the tree is cut or still note.
	Whole   string
	Text    bool
	Traffic bool
	Flows   []traffic.Flow
}

// Report renders what changed since the caller's last report and moves the cursor.
func (c *Cursor) Report(in Input, m Mode) string {
	if m == None {
		return ""
	}
	lim := m.limits()
	c.mu.Lock()
	defer c.mu.Unlock()
	var b strings.Builder
	fmt.Fprintf(&b, "settled %dms · display %d · work %s\n", in.Settled.Milliseconds(), in.Display, in.Work)
	c.ui(&b, in, m, lim)
	if in.Traffic {
		c.net(&b, in.Flows, m, lim)
	} else {
		b.WriteString("net hidden: the owner does not let agents see traffic\n")
	}
	out := strings.TrimRight(b.String(), "\n")
	if len(out) > lim.max {
		const more = "\n… cut; use device_ui_tree and traffic_grep for the rest"
		out = sketch.Fit(out, lim.max-len(more)) + more
	}
	return out
}

// Shown says whether the caller has this whole screen before it already.
func (c *Cursor) Shown(whole string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return whole != "" && c.shown == whole
}

// Show keeps the whole screen the caller was given and answers its number; an empty one means it has none.
func (c *Cursor) Show(whole string, root agenttools.UINode, display int, text bool) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.shown = whole
	lines := Places(root, text)
	if whole == "" || len(lines) >= maxScreen {
		return 0
	}
	if given, changes := c.like(display, text, lines); given != nil && len(changes) == 0 {
		return given.n
	}
	return c.keep(display, text, lines).n
}

// given is a screen the caller was given whole, as it stood when the caller last heard of it.
type given struct {
	n, display int
	text       bool
	lines      []string
	changed    int
}

func (c *Cursor) keep(display int, text bool, lines []string) *given {
	c.last++
	g := &given{n: c.last, display: display, text: text, lines: lines}
	if c.screens = append(c.screens, g); len(c.screens) > maxGiven {
		c.screens = c.screens[1:]
	}
	return g
}

// like finds the given screen that differs least from lines, and the lines that say how.
func (c *Cursor) like(display int, text bool, lines []string) (best *given, changes []string) {
	for _, g := range slices.Backward(c.screens) {
		if g.display != display || g.text != text {
			continue
		}
		if ch := changed(g.lines, lines); best == nil || len(ch) < len(changes) {
			best, changes = g, ch
		}
	}
	return best, changes
}

// changed lists what came (+), what moved (~) and what went (−), with the old place where several have the same name.
func changed(before, after []string) []string {
	added, removed := diff(before, after)
	same := map[string]int{}
	for _, lines := range [][]string{before, after} {
		n := map[string]int{}
		for _, l := range lines {
			n[name(l)]++
			same[name(l)] = max(same[name(l)], n[name(l)])
		}
	}
	gone := map[string][]string{}
	for _, l := range removed {
		gone[name(l)] = append(gone[name(l)], l)
	}
	var out []string
	for _, l := range added {
		n := name(l)
		old := gone[n]
		if len(old) == 0 {
			out = append(out, "+ "+l)
			continue
		}
		gone[n] = old[1:]
		if same[n] > 1 {
			l += " (was" + strings.TrimPrefix(old[0], n) + ")"
		}
		out = append(out, "~ "+l)
	}
	for _, l := range removed {
		n := name(l)
		if !slices.Contains(gone[n], l) {
			continue
		}
		at := slices.Index(gone[n], l)
		gone[n] = slices.Delete(slices.Clone(gone[n]), at, at+1)
		if same[n] == 1 {
			l = n
		}
		out = append(out, "− "+l)
	}
	return out
}

// name is a line of Places without its place.
func name(line string) string {
	if before, ok := strings.CutSuffix(line, offScreen); ok {
		return before
	}
	before, _, _ := strings.CutLast(line, " @")
	return before
}

func size(lines []string) int {
	n := 0
	for _, l := range lines {
		n += len(l) + 3
	}
	return n
}

// full lists the whole screen with the places to tap, or what changed since the caller was given it.
func (c *Cursor) full(b *strings.Builder, in Input) {
	lines := Places(*in.Tree, in.Text)
	note := ""
	if in.Tree.Moving {
		note = " · still scrolling, places may be off"
	}
	if in.Tree.Truncated {
		note += " · the phone cut the tree"
	}
	c.shown = in.Whole
	if g, changes := c.like(in.Display, in.Text, lines); g != nil && (len(changes) == 0 || size(changes) < size(lines)/2 && size(changes) < maxPlaces && g.changed+len(changes) <= max(len(lines), minChanged)) {
		if g.lines, g.changed = lines, g.changed+len(changes); len(changes) == 0 {
			fmt.Fprintf(b, " · screen s%d, unchanged since you saw it%s\n", g.n, note)
			return
		}
		fmt.Fprintf(b, " · screen s%d as you last saw it, but + new, ~ moved, − gone (device_ui_tree with full has all)%s\n", g.n, note)
		for _, l := range changes {
			b.WriteString("  " + l + "\n")
		}
		return
	}
	if len(lines) >= maxScreen || size(lines) > maxPlaces {
		c.shown = ""
		fmt.Fprintf(b, " · what has a text or can be tapped, with the middle of its place%s\n", note)
		n := 0
		for i, l := range lines {
			if n += len(l) + 3; n > maxPlaces {
				fmt.Fprintf(b, "  …+%d more (device_ui_tree)\n", len(lines)-i)
				break
			}
			b.WriteString("  " + l + "\n")
		}
		return
	}
	fmt.Fprintf(b, " · screen s%d: what has a text or can be tapped, with the middle of its place%s\n", c.keep(in.Display, in.Text, lines).n, note)
	for _, l := range lines {
		b.WriteString("  " + l + "\n")
	}
}

func (c *Cursor) ui(b *strings.Builder, in Input, m Mode, lim limits) {
	if in.Tree == nil {
		b.WriteString("ui unavailable\n")
		return
	}
	pkg, title := window(*in.Tree)
	lines := Screen(*in.Tree, in.Text)
	fmt.Fprintf(b, "ui %s", cmpOr(pkg, "?"))
	if title != "" && in.Text {
		fmt.Fprintf(b, " %q", textcap.Line(title, 60))
	}
	if c.seen && c.pkg != pkg && c.pkg != "" {
		fmt.Fprintf(b, " (was %s)", c.pkg)
	}
	switch {
	case m == Full:
		c.full(b, in)
	case !c.seen:
		fmt.Fprintf(b, " · %d nodes\n", len(lines))
		list(b, "·", lines, lim.nodes)
	default:
		added, removed := diff(c.screen, lines)
		if len(added)+len(removed) == 0 {
			b.WriteString(" · unchanged\n")
			break
		}
		fmt.Fprintf(b, " +%d −%d\n", len(added), len(removed))
		na := min(len(added), max(lim.nodes-min(len(removed), lim.nodes/3), lim.nodes*2/3))
		list(b, "+", added, na)
		list(b, "−", removed, lim.nodes-na)
	}
	if c.shown != in.Whole {
		c.shown = ""
	}
	c.pkg, c.screen, c.seen = pkg, lines, true
}

func list(b *strings.Builder, mark string, lines []string, n int) {
	for i, l := range lines {
		if i >= n {
			fmt.Fprintf(b, "  %s …+%d more\n", mark, len(lines)-n)
			return
		}
		fmt.Fprintf(b, "  %s %s\n", mark, l)
	}
}

func window(root agenttools.UINode) (string, string) {
	var first *agenttools.UINode
	for i := range root.Children {
		w := &root.Children[i]
		if first == nil {
			first = w
		}
		if w.Focused {
			return w.Package, w.Text
		}
	}
	if first == nil {
		return root.Package, ""
	}
	return first.Package, first.Text
}

// Screen lists the nodes worth reporting: role, text or description, resource id.
// Without text, only nodes with a resource id are listed and their text is left out.
func Screen(root agenttools.UINode, text bool) []string {
	return walk(root, func(n agenttools.UINode) string { return line(n, text) })
}

func walk(root agenttools.UINode, line func(agenttools.UINode) string) []string {
	var out []string
	var walk func(n agenttools.UINode, depth int)
	walk = func(n agenttools.UINode, depth int) {
		if len(out) >= maxScreen || depth > 60 {
			return
		}
		if n.Class != "window" && n.Class != "display" {
			if l := line(n); l != "" {
				out = append(out, l)
			}
		}
		for _, ch := range n.Children {
			walk(ch, depth+1)
		}
	}
	walk(root, 0)
	return out
}

func line(n agenttools.UINode, text bool) string {
	label := n.Text
	attr := ""
	if label == "" && n.Desc != "" {
		label, attr = n.Desc, "desc "
	}
	id := n.Resource
	if _, after, ok := strings.Cut(id, ":id/"); ok {
		id = after
	}
	if !text {
		label = ""
	}
	if label == "" && id == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString(role(n))
	if label != "" {
		fmt.Fprintf(&b, " %s%q", attr, short(label, 60))
	}
	if id != "" {
		fmt.Fprintf(&b, " id=%s", textcap.Line(id, 60))
	}
	return b.String() + state(n)
}

func state(n agenttools.UINode) string {
	s := ""
	if n.Checked {
		s += " checked"
	}
	if n.Selected {
		s += " selected"
	}
	if !n.Enabled && (n.Clickable || Control(n)) {
		s += " disabled"
	}
	return s
}

var roles = map[string]string{
	"Button": "button", "ImageButton": "button", "MaterialButton": "button", "TextView": "text", "EditText": "field",
	"TextInputEditText": "field", "ImageView": "image", "CheckBox": "checkbox", "Switch": "switch", "SwitchCompat": "switch",
	"RadioButton": "radio", "ProgressBar": "progress", "SeekBar": "slider", "Spinner": "dropdown", "WebView": "web",
	"TabWidget": "tabs", "Toolbar": "toolbar", "RecyclerView": "list", "ListView": "list", "ScrollView": "scroll",
}

func role(n agenttools.UINode) string {
	if n.Role != "" {
		return textcap.Line(n.Role, 30)
	}
	c := n.Class
	if _, after, ok := strings.CutLast(c, "."); ok {
		c = after
	}
	if r, ok := roles[c]; ok {
		return r
	}
	if n.Clickable {
		return "button"
	}
	if c == "" {
		return "node"
	}
	return strings.ToLower(textcap.Line(c, 30))
}

func diff(before, after []string) (added, removed []string) {
	left := map[string]int{}
	for _, l := range before {
		left[l]++
	}
	for _, l := range after {
		if left[l] > 0 {
			left[l]--
			continue
		}
		added = append(added, l)
	}
	now := map[string]int{}
	for _, l := range after {
		now[l]++
	}
	for _, l := range before {
		if now[l] > 0 {
			now[l]--
			continue
		}
		removed = append(removed, l)
	}
	return added, removed
}

type group struct {
	key   string
	flows []traffic.Flow
}

func (c *Cursor) net(b *strings.Builder, flows []traffic.Flow, m Mode, lim limits) {
	if len(flows) == 0 {
		return
	}
	var groups []*group
	byKey := map[string]*group{}
	hidden, static := map[string]int{}, map[string]int{}
	for _, f := range flows {
		c.flow = max(c.flow, f.ID)
		switch {
		case !f.Decrypted:
			hidden[f.Host]++
		case isStatic(f):
			static[f.Host]++
		default:
			k := sketch.Endpoint(f.Method, f.Host, f.URL)
			g := byKey[k]
			if g == nil {
				g = &group{key: k}
				byKey[k] = g
				groups = append(groups, g)
			}
			g.flows = append(g.flows, f)
		}
	}
	fmt.Fprintf(b, "net %d calls (cursor f:%d)\n", len(flows), c.flow)
	for i, g := range groups {
		if i >= lim.endpoints {
			fmt.Fprintf(b, "  …+%d endpoints (traffic_grep)\n", len(groups)-i)
			break
		}
		c.endpoint(b, g, m)
	}
	fold(b, "static", static)
	fold(b, "not decrypted", hidden)
}

func (c *Cursor) endpoint(b *strings.Builder, g *group, m Mode) {
	first, last := g.flows[0], g.flows[len(g.flows)-1]
	ids := "f" + strconv.FormatUint(first.ID, 10)
	if len(g.flows) > 1 {
		ids += "…f" + strconv.FormatUint(last.ID, 10)
	}
	var codes []string
	for _, f := range g.flows {
		s := status(f)
		if !slices.Contains(codes, s) {
			codes = append(codes, s)
		}
	}
	head := fmt.Sprintf("  %s %s", ids, g.key)
	if len(g.flows) > 1 {
		head += fmt.Sprintf(" ×%d", len(g.flows))
	}
	head += " " + strings.Join(codes, ",") + " " + sketch.Size(int(last.RespSize))
	resp := sketch.Decoded(last, true)
	brief := sketch.Of(resp, sketch.Options{Depth: 2, Max: sketch.MaxLine})
	changed := brief.Shape != "" && c.shapes[g.key] != brief.Shape
	if changed && len(c.shapes) < maxShapes {
		c.shapes[g.key] = brief.Shape
	}
	if m != Full {
		if changed {
			head += " " + brief.Text
		}
		b.WriteString(sketch.Fit(head, sketch.MaxLine) + "\n")
		return
	}
	b.WriteString(sketch.Fit(head, sketch.MaxLine) + "\n")
	if !changed {
		return
	}
	if req := sketch.Decoded(last, false); len(req.Body) > 0 {
		fmt.Fprintf(b, "    req  %s\n", sketch.Of(req, sketch.Options{Samples: true, Max: sketch.MaxContract}).Text)
	}
	full := sketch.Of(resp, sketch.Options{Samples: true, Max: sketch.MaxContract})
	fmt.Fprintf(b, "    resp %s [shape %s]\n", full.Text, full.Shape)
}

func fold(b *strings.Builder, what string, hosts map[string]int) {
	if len(hosts) == 0 {
		return
	}
	names := make([]string, 0, len(hosts))
	n := 0
	for h, k := range hosts {
		names = append(names, h)
		n += k
	}
	slices.SortFunc(names, func(x, y string) int {
		if hosts[x] != hosts[y] {
			return hosts[y] - hosts[x]
		}
		return strings.Compare(x, y)
	})
	parts := make([]string, 0, 4)
	for i, h := range names {
		if i >= 4 {
			parts = append(parts, fmt.Sprintf("…+%d hosts", len(names)-4))
			break
		}
		p := textcap.Line(h, 60)
		if hosts[h] > 1 {
			p += fmt.Sprintf(" ×%d", hosts[h])
		}
		parts = append(parts, p)
	}
	b.WriteString(sketch.Fit(fmt.Sprintf("  · +%d %s: %s", n, what, strings.Join(parts, ", ")), sketch.MaxLine) + "\n")
}

var staticExt = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".svg": true, ".ico": true, ".css": true, ".js": true, ".woff": true, ".woff2": true, ".ttf": true, ".mp4": true, ".m3u8": true, ".ts": true}

func isStatic(f traffic.Flow) bool {
	ct := strings.ToLower(sketch.Header(f.RespHead, "content-type"))
	for _, p := range []string{"image/", "font/", "video/", "audio/", "text/css", "javascript"} {
		if strings.Contains(ct, p) {
			return true
		}
	}
	if u, err := url.Parse(f.URL); err == nil {
		return staticExt[strings.ToLower(path.Ext(u.Path))]
	}
	return false
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
