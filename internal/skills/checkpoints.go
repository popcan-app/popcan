package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
)

const (
	checkDefault = 5 * time.Second
	checkMax     = 60 * time.Second
	checkTick    = 250 * time.Millisecond
	checkQuiet   = time.Second
	maxTreeNodes = 5000
	maxCheckData = 2048
)

type uiCond struct {
	Text     string `json:"text,omitempty"`
	Desc     string `json:"desc,omitempty"`
	ID       string `json:"id,omitempty"`
	Resource string `json:"resource,omitempty"`
	Class    string `json:"class,omitempty"`
	Package  string `json:"package,omitempty"`
	Exact    bool   `json:"exact,omitempty"`
	Gone     bool   `json:"gone,omitempty"`
}

func (u uiCond) empty() bool {
	return u.Text == "" && u.Desc == "" && u.ID == "" && u.Resource == "" && u.Class == "" && u.Package == ""
}

type pageCond struct {
	Text   string `json:"text"`
	Format string `json:"format,omitempty"`
}

type sqlCond struct {
	App     string `json:"app"`
	Profile int    `json:"profile,omitempty"`
	DB      string `json:"db"`
	Query   string `json:"query"`
	Args    []any  `json:"args,omitempty"`
}

type checkOpts struct {
	UI        *uiCond         `json:"ui"`
	App       string          `json:"app"`
	Page      *pageCond       `json:"page"`
	Flow      *flowFilter     `json:"flow"`
	Shape     json.RawMessage `json:"shape"`
	SQL       *sqlCond        `json:"sql"`
	Code      *CodeQuery      `json:"code"`
	TimeoutMs int             `json:"timeoutMs"`
	Hint      string          `json:"hint"`
	Display   *int            `json:"display"`
}

type NodeView struct {
	Text     string `json:"text,omitempty"`
	Desc     string `json:"desc,omitempty"`
	Resource string `json:"resource,omitempty"`
	Class    string `json:"class,omitempty"`
	Package  string `json:"package,omitempty"`
	Bounds   [4]int `json:"bounds"`
}

type NearMatch struct {
	NodeView
	Score float64 `json:"score"`
}

type Drift struct {
	Endpoint string   `json:"endpoint"`
	Added    []string `json:"added,omitempty"`
	Removed  []string `json:"removed,omitempty"`
}

type checkResult struct {
	Node *NodeView           `json:"node,omitempty"`
	Flow *FlowView           `json:"flow,omitempty"`
	Body any                 `json:"body,omitempty"`
	Rows *agenttools.AppRows `json:"rows,omitempty"`
	Code *CodeSignal         `json:"code,omitempty"`
	Page *pageView           `json:"page,omitempty"`
}

type pageView struct {
	URL   string `json:"url"`
	Title string `json:"title"`
}

type checker struct {
	devices agenttools.Devices
	web     agenttools.WebContent
	appdata agenttools.AppData
	codes   Codes
	flows   trafficSource
	granted []string
	slug    string
	profile int
	display int
	tick    time.Duration
}

type checkFail struct {
	kind     string
	expected any
	observed any
	final    bool
	drift    []Drift
	tree     *agenttools.UINode
}

func has(granted []string, need string) bool {
	if slices.Contains(granted, need) || slices.Contains(granted, "*") {
		return true
	}
	if i := strings.Index(need, ":"); i > 0 {
		return slices.Contains(granted, need[:i+1]+"*")
	}
	return false
}

func capJSON(v any) json.RawMessage {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil || len(b) > maxCheckData {
		return json.RawMessage(`{"truncated":true}`)
	}
	return b
}

func (k *checker) needs(o checkOpts) error {
	var need []string
	if o.UI != nil || o.App != "" {
		need = append(need, "devices")
	}
	if o.Page != nil {
		need = append(need, "web")
	}
	if o.Flow != nil || len(o.Shape) > 0 {
		need = append(need, "traffic")
	}
	if o.SQL != nil {
		if !agenttools.ValidPackage(o.SQL.App) || !agenttools.ValidProfile(o.SQL.Profile) {
			return errArgs
		}
		need = append(need, "appdata:"+o.SQL.App)
	}
	if o.Code != nil {
		need = append(need, "codes")
	}
	for _, n := range need {
		if !has(k.granted, n) {
			return fmt.Errorf("%w: checkpoint needs %s", scripthost.ErrCapability, n)
		}
	}
	return nil
}

func (k *checker) displayFor(o checkOpts) int {
	disp := k.display
	if o.Display != nil {
		disp = *o.Display
	}
	return disp
}

func (k *checker) evaluate(ctx context.Context, cp scripthost.Checkpoint, since uint64) (checkResult, *checkFail, time.Duration, error) {
	var o checkOpts
	if len(cp.Opts) > 0 && string(cp.Opts) != "null" && json.Unmarshal(cp.Opts, &o) != nil {
		return checkResult{}, nil, 0, errArgs
	}
	if o.UI != nil && o.UI.empty() || o.Page != nil && o.Page.Text == "" || len(o.Shape) > 0 && o.Flow == nil {
		return checkResult{}, nil, 0, errArgs
	}
	if o.Flow != nil {
		if err := o.Flow.check(); err != nil {
			return checkResult{}, nil, 0, err
		}
	}
	if err := k.needs(o); err != nil {
		return checkResult{}, nil, 0, err
	}
	timeout := checkDefault
	if o.TimeoutMs > 0 {
		timeout = min(time.Duration(o.TimeoutMs)*time.Millisecond, checkMax)
	}
	tick := k.tick
	if tick <= 0 {
		tick = checkTick
	}
	start := time.Now()
	deadline := start.Add(timeout)
	onScreen, onRest := o.UI != nil || o.App != "", o.Page != nil || o.Flow != nil || o.SQL != nil
	var (
		node    *NodeView
		screen  *checkFail
		changed <-chan struct{}
		watched bool
		seen    time.Time
	)
	look := onScreen
	for {
		var res checkResult
		var err error
		looked := look
		if look {
			seen = time.Now()
			if node, screen, err = k.screen(ctx, o); err != nil {
				return checkResult{}, nil, time.Since(start), err
			}
		}
		fail := screen
		if fail == nil {
			if res, fail, err = k.rest(ctx, o, since); err != nil {
				return checkResult{}, nil, time.Since(start), err
			}
			res.Node = node
		}
		if fail == nil && onScreen && !looked {
			look = true
			continue
		}
		if fail == nil {
			if o.Code != nil {
				left := max(time.Until(deadline), 0)
				sig, err := k.codes.Wait(ctx, commCaller(ctx, k.slug), *o.Code, left)
				if err != nil {
					if errors.Is(err, ErrCodeTimeout) {
						return checkResult{}, &checkFail{kind: scripthost.FailCode, expected: o.Code}, time.Since(start), nil
					}
					return checkResult{}, nil, time.Since(start), codeErr(err)
				}
				c := capSignal(sig)
				res.Code = &c
			}
			return res, nil, time.Since(start), nil
		}
		if fail.final || !time.Now().Before(deadline) {
			return checkResult{}, fail, time.Since(start), nil
		}
		if onScreen && !watched {
			watched = true
			if w, ok := k.devices.(agenttools.ScreenWatcher); ok {
				if ch, stop, err := w.WatchScreen(ctx, k.displayFor(o)); err == nil {
					defer stop()
					changed, look = ch, true
					continue
				}
			}
		}
		wait := tick
		if changed != nil && (screen != nil || !onRest) {
			wait = checkQuiet
		}
		t := time.NewTimer(min(wait, time.Until(deadline)))
		select {
		case <-ctx.Done():
			t.Stop()
			return checkResult{}, nil, time.Since(start), ctx.Err()
		case _, ok := <-changed:
			t.Stop()
			if !ok {
				changed = nil
			}
			look = true
		case <-t.C:
			look = onScreen && (changed == nil || time.Since(seen) >= checkQuiet || !time.Now().Before(deadline))
		}
	}
}

func (k *checker) screen(ctx context.Context, o checkOpts) (*NodeView, *checkFail, error) {
	if k.devices == nil {
		return nil, nil, fmt.Errorf("%w: checkpoint needs a phone", scripthost.ErrScript)
	}
	root, err := k.devices.UITree(ctx, k.displayFor(o))
	if err != nil {
		return nil, nil, toolErr(err)
	}
	if o.App != "" {
		if top := topPackage(root); top != o.App {
			return nil, &checkFail{kind: scripthost.FailApp, expected: o.App, observed: map[string]string{"package": top}, tree: &root}, nil
		}
	}
	if o.UI == nil {
		return nil, nil, nil
	}
	n, found := findNode(root, *o.UI)
	if found == o.UI.Gone {
		obs := any(map[string]string{"screen": topPackage(root)})
		if found {
			obs = view(n)
		}
		return nil, &checkFail{kind: scripthost.FailUI, expected: o.UI, observed: obs, tree: &root}, nil
	}
	if !found {
		return nil, nil, nil
	}
	v := view(n)
	return &v, nil, nil
}

func (k *checker) rest(ctx context.Context, o checkOpts, since uint64) (checkResult, *checkFail, error) {
	var res checkResult
	disp := k.displayFor(o)
	if o.Page != nil {
		if k.web == nil {
			return res, nil, fmt.Errorf("%w: checkpoint needs a phone", scripthost.ErrScript)
		}
		format := "text"
		if o.Page.Format == "markdown" {
			format = "markdown"
		}
		p, err := k.web.Page(ctx, disp, agenttools.PageOptions{Format: format, MaxBytes: 256 << 10})
		if err != nil {
			return res, nil, toolErr(err)
		}
		if !strings.Contains(strings.ToLower(p.Text+p.Markdown), strings.ToLower(o.Page.Text)) {
			return res, &checkFail{kind: scripthost.FailPage, expected: o.Page, observed: pageView{URL: sketch.MaskURL(p.URL), Title: textcap.Line(p.Title, 200)}}, nil
		}
		res.Page = &pageView{URL: sketch.MaskURL(p.URL), Title: textcap.Line(p.Title, 200)}
	}
	if o.Flow != nil {
		f, fail, err := k.flow(ctx, *o.Flow, o.Shape, since)
		if err != nil || fail != nil {
			return res, fail, err
		}
		v := viewFlow(f)
		res.Flow = &v
		if len(o.Shape) > 0 {
			res.Body, _ = sketch.JSON(sketch.Decoded(f, true))
		}
	}
	if o.SQL != nil {
		profile := o.SQL.Profile
		if profile == 0 {
			profile = k.profile
		}
		rows, err := k.appdata.Query(ctx, o.SQL.App, profile, o.SQL.DB, o.SQL.Query, o.SQL.Args, 20)
		if err != nil {
			return res, &checkFail{kind: scripthost.FailSQL, expected: o.SQL, observed: map[string]string{"error": toolErr(err).Error()}, final: true}, nil
		}
		if len(rows.Rows) == 0 {
			return res, &checkFail{kind: scripthost.FailSQL, expected: o.SQL, observed: map[string]int{"rows": 0}}, nil
		}
		res.Rows = &rows
	}
	return res, nil, nil
}

func (k *checker) flow(ctx context.Context, q flowFilter, shape json.RawMessage, since uint64) (traffic.Flow, *checkFail, error) {
	if k.flows.ring == nil {
		return traffic.Flow{}, nil, fmt.Errorf("%w: traffic is not available", scripthost.ErrScript)
	}
	wk, err := k.flows.work(ctx)
	if err != nil {
		return traffic.Flow{}, nil, err
	}
	loose := q
	loose.Status = nil
	var seen, statuses []string
	for _, f := range k.flows.ring.OfWork(wk, since, traffic.RingSize) {
		if !loose.match(f) {
			if len(seen) < 5 {
				seen = append(seen, viewFlow(f).Endpoint)
			}
			continue
		}
		if !q.match(f) {
			statuses = append(statuses, strconv.Itoa(f.Status))
			continue
		}
		if len(shape) == 0 {
			return f, nil, nil
		}
		body, ok := sketch.JSON(sketch.Decoded(f, true))
		raw, _ := json.Marshal(body)
		if ok && scripthost.Validate(shape, raw, 4<<20) == nil {
			return f, nil, nil
		}
		ep := viewFlow(f).Endpoint
		return traffic.Flow{}, &checkFail{kind: scripthost.FailShape, expected: shape, observed: map[string]any{"endpoint": ep, "keys": keysOf(body)}, final: true, drift: drift(ep, shape, body)}, nil
	}
	if len(statuses) > 0 {
		return traffic.Flow{}, &checkFail{kind: scripthost.FailStatus, expected: q, observed: map[string]any{"status": statuses}}, nil
	}
	return traffic.Flow{}, &checkFail{kind: scripthost.FailFlow, expected: q, observed: map[string]any{"seen": seen}}, nil
}

func keysOf(v any) []string {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

func drift(endpoint string, schema json.RawMessage, body any) []Drift {
	var sc struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if json.Unmarshal(schema, &sc) != nil || sc.Properties == nil {
		return nil
	}
	want := map[string]bool{}
	for k := range sc.Properties {
		want[k] = true
	}
	got := map[string]bool{}
	for _, k := range keysOf(body) {
		got[k] = true
	}
	d := Drift{Endpoint: endpoint}
	for k := range got {
		if !want[k] {
			d.Added = append(d.Added, k)
		}
	}
	for k := range want {
		if !got[k] {
			d.Removed = append(d.Removed, k)
		}
	}
	slices.Sort(d.Added)
	slices.Sort(d.Removed)
	if len(d.Added) == 0 && len(d.Removed) == 0 {
		return nil
	}
	return []Drift{d}
}

func view(n agenttools.UINode) NodeView {
	return NodeView{Text: textcap.Line(n.Text, 200), Desc: textcap.Line(n.Desc, 200), Resource: textcap.Line(n.Resource, 200), Class: textcap.Line(n.Class, 120), Package: n.Package, Bounds: n.Bounds}
}

func topPackage(root agenttools.UINode) string {
	pkg := ""
	walkTree(root, func(n agenttools.UINode) bool {
		if n.Package != "" {
			pkg = n.Package
			return false
		}
		return true
	})
	return pkg
}

func walkTree(root agenttools.UINode, f func(agenttools.UINode) bool) {
	seen := 0
	var walk func(n agenttools.UINode, depth int) bool
	walk = func(n agenttools.UINode, depth int) bool {
		seen++
		if seen > maxTreeNodes || depth > 80 || !f(n) {
			return false
		}
		for _, c := range n.Children {
			if !walk(c, depth+1) {
				return false
			}
		}
		return true
	}
	walk(root, 0)
}

func textMatch(have, want string, exact bool) bool {
	if want == "" {
		return true
	}
	if exact {
		return have == want
	}
	return strings.Contains(strings.ToLower(have), strings.ToLower(want))
}

func idMatch(have, want string) bool {
	if want == "" {
		return true
	}
	if have == want {
		return true
	}
	_, after, ok := strings.Cut(have, ":id/")
	return ok && after == want
}

func classMatch(have, want string) bool {
	if want == "" || have == want {
		return true
	}
	return strings.HasSuffix(have, "."+want)
}

func nodeMatch(n agenttools.UINode, u uiCond) bool {
	return textMatch(n.Text, u.Text, u.Exact) && textMatch(n.Desc, u.Desc, u.Exact) && idMatch(n.Resource, u.ID) && idMatch(n.Resource, u.Resource) &&
		classMatch(n.Class, u.Class) && (u.Package == "" || n.Package == u.Package)
}

func findNode(root agenttools.UINode, u uiCond) (agenttools.UINode, bool) {
	var hit agenttools.UINode
	found := false
	walkTree(root, func(n agenttools.UINode) bool {
		if nodeMatch(n, u) {
			hit, found = n, true
			return false
		}
		return true
	})
	return hit, found
}

func nearMatches(root agenttools.UINode, u uiCond, limit int) []NearMatch {
	var out []NearMatch
	walkTree(root, func(n agenttools.UINode) bool {
		score := 0.0
		for _, p := range [][2]string{{n.Text, u.Text}, {n.Desc, u.Desc}, {n.Text, u.Desc}, {n.Desc, u.Text}, {idTail(n.Resource), idTail(u.ID + u.Resource)}} {
			if p[0] != "" && p[1] != "" {
				score = max(score, similarity(p[0], p[1]))
			}
		}
		if u.Class != "" && classMatch(n.Class, u.Class) {
			score += 0.1
		}
		if score >= 0.3 {
			out = append(out, NearMatch{NodeView: view(n), Score: float64(int(min(score, 1)*100)) / 100})
		}
		return true
	})
	slices.SortStableFunc(out, func(a, b NearMatch) int {
		switch {
		case a.Score > b.Score:
			return -1
		case a.Score < b.Score:
			return 1
		}
		return 0
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func idTail(id string) string {
	if _, after, ok := strings.Cut(id, ":id/"); ok {
		return after
	}
	return id
}

func similarity(a, b string) float64 {
	a, b = strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b))
	if a == "" || b == "" {
		return 0
	}
	if strings.Contains(a, b) || strings.Contains(b, a) {
		return 0.8
	}
	ra, rb := []rune(a), []rune(b)
	if len(ra) > 64 {
		ra = ra[:64]
	}
	if len(rb) > 64 {
		rb = rb[:64]
	}
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	n := max(len(ra), len(rb))
	return 1 - float64(prev[len(rb)])/float64(n)
}
