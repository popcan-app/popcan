package skills

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
	"github.com/popcan-app/popcan/internal/work"
)

const (
	trafficWaitDefault = 8 * time.Second
	trafficWaitMax     = 60 * time.Second
	maxSinceFlows      = 100
)

type FlowView struct {
	ID          uint64 `json:"id"`
	Method      string `json:"method"`
	URL         string `json:"url"`
	Host        string `json:"host"`
	Path        string `json:"path"`
	Endpoint    string `json:"endpoint"`
	Status      int    `json:"status"`
	Package     string `json:"package"`
	ContentType string `json:"contentType"`
	ReqSize     int64  `json:"reqSize"`
	RespSize    int64  `json:"respSize"`
	Decrypted   bool   `json:"decrypted"`
	Replay      bool   `json:"replay"`
	Ms          int64  `json:"ms"`
}

func viewFlow(f traffic.Flow) FlowView {
	p := ""
	if u, err := url.Parse(f.URL); err == nil {
		p = u.Path
	}
	return FlowView{
		ID: f.ID, Method: f.Method, URL: f.URL, Host: f.Host, Path: p, Endpoint: sketch.Endpoint(f.Method, f.Host, f.URL), Status: f.Status, Package: f.Package,
		ContentType: sketch.Header(f.RespHead, "content-type"), ReqSize: f.ReqSize, RespSize: f.RespSize, Decrypted: f.Decrypted, Replay: f.Replay, Ms: f.Duration.Milliseconds(),
	}
}

type flowFilter struct {
	Host    string  `json:"host"`
	Path    string  `json:"path"`
	Method  string  `json:"method"`
	Package string  `json:"package"`
	Status  any     `json:"status"`
	Body    *string `json:"body"`
}

const maxBodyFilter = 1000

func filterArg(a []any, i int) (flowFilter, error) {
	var q flowFilter
	if i >= len(a) || a[i] == nil {
		return q, nil
	}
	if err := into(a, i, &q); err != nil {
		return q, err
	}
	return q, q.check()
}

func (q flowFilter) check() error {
	if q.Body != nil && len(*q.Body) > maxBodyFilter {
		return fmt.Errorf("%w: a flow filter's body is at most %d bytes; filter on a shorter part of it", scripthost.ErrScript, maxBodyFilter)
	}
	return nil
}

func (q flowFilter) match(f traffic.Flow) bool {
	v := viewFlow(f)
	if q.Host != "" && !strings.Contains(v.Host, q.Host) || q.Method != "" && !strings.EqualFold(v.Method, q.Method) || q.Package != "" && v.Package != q.Package {
		return false
	}
	if q.Path != "" {
		if strings.Contains(q.Path, "{") {
			if sketch.Template(v.Path) != q.Path {
				return false
			}
		} else if !strings.Contains(v.Path, q.Path) {
			return false
		}
	}
	if q.Body != nil {
		if *q.Body == "" {
			if f.ReqSize > 0 || len(f.ReqBody) > 0 {
				return false
			}
		} else if len(*q.Body) > maxBodyFilter || !bytes.Contains(sketch.Decoded(f, false).Body, []byte(*q.Body)) {
			return false
		}
	}
	switch s := q.Status.(type) {
	case float64:
		return f.Status == int(s)
	case []any:
		for _, x := range s {
			if n, ok := x.(float64); ok && f.Status == int(n) {
				return true
			}
		}
		return false
	}
	return true
}

// trafficSource is what the traffic module reads: the flow ring, the work a call runs
// under, and the mark new flows count from. replay sends a flow of the work again; granted
// and policy are the run's needs and hosts, which a replay must be within.
type trafficSource struct {
	ring    *traffic.Ring
	work    func(ctx context.Context) (string, error)
	mark    func() uint64
	replay  Replayer
	granted []string
	policy  func(ctx context.Context) fetch.Policy
	// unread says that the browser's own traffic is not read, because the owner chose nothing for it.
	unread func(ctx context.Context) bool
	// fixtures says what a test has recorded. Nothing more will come there, so nothing waits.
	fixtures string
}

func (src trafficSource) unrecorded(call, what string) error {
	return fmt.Errorf("%w: %s: no recorded flow for %s; %s", scripthost.ErrScript, call, what, src.fixtures)
}

func (q flowFilter) String() string {
	var out []string
	for _, p := range [][2]string{{"method", q.Method}, {"host", q.Host}, {"path", q.Path}, {"package", q.Package}} {
		if p[1] != "" {
			out = append(out, p[0]+" "+textcap.Line(p[1], 200))
		}
	}
	if q.Status != nil {
		out = append(out, fmt.Sprintf("status %v", q.Status))
	}
	if q.Body != nil {
		out = append(out, "this body")
	}
	if len(out) == 0 {
		return "any request"
	}
	return strings.Join(out, ", ")
}

func (src trafficSource) browserUnread(ctx context.Context, pkg string) bool {
	return traffic.IsBrowser(pkg) && src.unread != nil && src.unread(ctx)
}

// nothing is why no request matched: a run that may use the browser is told that its traffic is not read.
func (src trafficSource) nothing(ctx context.Context, q flowFilter, why error) error {
	if (q.Package == "" && slices.Contains(src.granted, "apps:"+traffic.Browser) || q.Package != "") && src.browserUnread(ctx, cmp.Or(q.Package, traffic.Browser)) {
		return fmt.Errorf("%w; %w", why, traffic.ErrBrowser)
	}
	return why
}

// Replayer sends a flow of a work again with another path or query (network.Service.Replay).
type Replayer func(ctx context.Context, work string, id uint64, ch traffic.ReplayChange) (traffic.Flow, error)

func runWork(ctx context.Context) (string, error) {
	w, ok := work.From(ctx)
	if !ok {
		return "", fmt.Errorf("%w: traffic needs the run's lease", scripthost.ErrScript)
	}
	return w.ID, nil
}

const captureJS = `function (f, filter, opts) {
  var m = this.mark();
  var result = f();
  var o = Object.assign({}, opts || {}, { since: m });
  return { result: result, flow: this.wait(filter || {}, o) };
}`

func trafficModule(src trafficSource) scripthost.Module {
	if src.ring == nil {
		return nil
	}
	flowsAfter := func(ctx context.Context, after uint64, q flowFilter, limit int) ([]traffic.Flow, error) {
		wk, err := src.work(ctx)
		if err != nil {
			return nil, err
		}
		var out []traffic.Flow
		for _, f := range src.ring.OfWork(wk, after, traffic.RingSize) {
			if q.match(f) {
				out = append(out, f)
				if len(out) >= limit {
					break
				}
			}
		}
		return out, nil
	}
	get := func(ctx context.Context, a []any) (traffic.Flow, error) {
		var id uint64
		switch v := argAt(a, 0).(type) {
		case float64:
			id = uint64(v)
		case map[string]any:
			n, _ := v["id"].(float64)
			id = uint64(n)
		}
		wk, err := src.work(ctx)
		if err != nil {
			return traffic.Flow{}, err
		}
		f, ok := src.ring.View(id)
		if id == 0 || !ok || f.Work != wk {
			return traffic.Flow{}, fmt.Errorf("%w: no such flow in this run; pass the flow that traffic.capture, traffic.wait or a checkpoint answered, or its id", scripthost.ErrScript)
		}
		return f, nil
	}
	fn := func(f func(ctx context.Context, a []any) (any, error)) scripthost.Func {
		return scripthost.Func{Need: "traffic", Call: f}
	}
	return scripthost.Module{
		"mark": fn(func(context.Context, []any) (any, error) { return src.mark(), nil }),
		"since": fn(func(ctx context.Context, a []any) (any, error) {
			q, err := filterArg(a, 1)
			if err != nil {
				return nil, err
			}
			if src.browserUnread(ctx, q.Package) {
				return nil, fmt.Errorf("%w: traffic.since: %w", scripthost.ErrScript, traffic.ErrBrowser)
			}
			fs, err := flowsAfter(ctx, uint64(max(0, optNum(a, 0))), q, maxSinceFlows)
			out := make([]FlowView, 0, len(fs))
			for _, f := range fs {
				out = append(out, viewFlow(f))
			}
			return out, err
		}),
		"wait": fn(func(ctx context.Context, a []any) (any, error) {
			q, err := filterArg(a, 0)
			if err != nil {
				return nil, err
			}
			var o struct {
				Since     float64 `json:"since"`
				TimeoutMs float64 `json:"timeoutMs"`
			}
			if len(a) > 1 && a[1] != nil {
				if err := into(a, 1, &o); err != nil {
					return nil, err
				}
			}
			if src.browserUnread(ctx, q.Package) {
				return nil, fmt.Errorf("%w: traffic.wait: %w", scripthost.ErrScript, traffic.ErrBrowser)
			}
			wait := trafficWaitDefault
			if o.TimeoutMs > 0 {
				wait = min(time.Duration(o.TimeoutMs)*time.Millisecond, trafficWaitMax)
			}
			ch, stop := src.ring.Subscribe()
			defer stop()
			tick := time.NewTicker(250 * time.Millisecond)
			defer tick.Stop()
			deadline := time.NewTimer(wait)
			defer deadline.Stop()
			for {
				fs, err := flowsAfter(ctx, uint64(max(0, o.Since)), q, 1)
				if err != nil {
					return nil, err
				}
				if len(fs) > 0 {
					return viewFlow(fs[0]), nil
				}
				if src.fixtures != "" {
					return nil, src.unrecorded("traffic.wait", q.String())
				}
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-deadline.C:
					return nil, src.nothing(ctx, q, fmt.Errorf("%w: traffic.wait: no matching flow in %s; the action did not make the app send it, or the app's traffic is not captured", scripthost.ErrScript, wait))
				case <-ch:
				case <-tick.C:
				}
			}
		}),
		"json": fn(func(ctx context.Context, a []any) (any, error) {
			f, err := get(ctx, a)
			if err != nil {
				return nil, err
			}
			part := "resp"
			if len(a) > 2 {
				part = optStr(a, 2)
			}
			if !f.Decrypted && src.browserUnread(ctx, f.Package) {
				return nil, fmt.Errorf("%w: traffic.json: %w", scripthost.ErrScript, traffic.ErrBrowser)
			}
			if !f.Decrypted {
				return nil, fmt.Errorf("%w: traffic.json: the flow to %s was not decrypted (the app pins its certificate there, or its traffic is not captured); read the screen instead", scripthost.ErrScript, f.Host)
			}
			return flowJSON("traffic.json", f, a, 1, part != "req")
		}),
		"capture": {Need: "traffic", JS: captureJS},
		"replay": fn(func(ctx context.Context, a []any) (any, error) {
			wk, err := src.work(ctx)
			if err != nil {
				return nil, err
			}
			var f traffic.Flow
			if q, ok := argAt(a, 0).(map[string]any); ok && q["id"] == nil {
				filter, err := filterArg(a, 0)
				if err != nil {
					return nil, err
				}
				for _, x := range src.ring.OfWork(wk, 0, traffic.RingSize) {
					if !x.Replay && x.Decrypted && x.Error == "" && (x.Method == http.MethodGet || x.Method == http.MethodHead) && appGranted(src.granted, x.Package) && filter.match(x) {
						f = x
					}
				}
				if f.ID == 0 && src.fixtures != "" {
					return nil, src.unrecorded("traffic.replay", "a GET or HEAD with "+filter.String())
				}
				if f.ID == 0 {
					return nil, src.nothing(ctx, filter, fmt.Errorf("%w: traffic.replay: the app sent no decrypted request like that in this run; trigger it once in the app first", scripthost.ErrScript))
				}
			} else if f, err = get(ctx, a); err != nil {
				return nil, err
			}
			if !appGranted(src.granted, f.Package) {
				return nil, fmt.Errorf("%w: traffic.replay needs apps:%s", scripthost.ErrCapability, f.Package)
			}
			policy := src.policy(ctx)
			if why := fetch.Blocked(policy, f.Host); why != "" {
				return nil, withCause(fmt.Errorf("%w: traffic.replay: %s", scripthost.ErrCapability, why), fetch.ErrBlocked)
			}
			if why := fetch.Denial(policy, f.Host); why != "" {
				return nil, fmt.Errorf("%w: traffic.replay: %s", scripthost.ErrCapability, why)
			}
			ch, err := replayChange(a)
			if err != nil {
				return nil, err
			}
			if src.replay == nil {
				return nil, fmt.Errorf("%w: traffic.replay is not available here", scripthost.ErrScript)
			}
			out, err := src.replay(ctx, wk, f.ID, ch)
			if err != nil {
				return nil, replayErr(err)
			}
			if out.Error == traffic.ReplayBlocked {
				return nil, fmt.Errorf("%w: traffic.replay: the app's route blocks %s; retrying will not help", scripthost.ErrScript, out.Host)
			}
			if out.Error != "" {
				return nil, fmt.Errorf("%w: traffic.replay: the request did not complete (%s)", scripthost.ErrScript, out.Error)
			}
			if out.Status < 200 || out.Status > 299 {
				return nil, fmt.Errorf("%w: traffic.replay: %s answered %d; if the app's session expired, make the app send the request again", scripthost.ErrScript, sketch.Endpoint(out.Method, out.Host, out.URL), out.Status)
			}
			if out.Method == http.MethodHead {
				return nil, nil
			}
			return flowJSON("traffic.replay", out, a, 2, true)
		}),
	}
}

func replayChange(a []any) (traffic.ReplayChange, error) {
	var in struct {
		Path  string `json:"path"`
		Query any    `json:"query"`
	}
	if len(a) > 1 && a[1] != nil {
		raw, err := json.Marshal(a[1])
		if err != nil {
			return traffic.ReplayChange{}, errArgs
		}
		var keys map[string]json.RawMessage
		if json.Unmarshal(raw, &keys) != nil {
			return traffic.ReplayChange{}, errArgs
		}
		for k := range keys {
			if k != "path" && k != "query" {
				return traffic.ReplayChange{}, fmt.Errorf("%w: traffic.replay changes only path and query", scripthost.ErrScript)
			}
		}
		if json.Unmarshal(raw, &in) != nil {
			return traffic.ReplayChange{}, errArgs
		}
	}
	ch := traffic.ReplayChange{Path: in.Path}
	switch q := in.Query.(type) {
	case nil:
	case string:
		ch.Query = &q
	case map[string]any:
		v := url.Values{}
		for k, x := range q {
			switch x := x.(type) {
			case string:
				v.Set(k, x)
			case float64:
				v.Set(k, strconv.FormatFloat(x, 'f', -1, 64))
			case bool:
				v.Set(k, strconv.FormatBool(x))
			default:
				return traffic.ReplayChange{}, errArgs
			}
		}
		enc := v.Encode()
		ch.Query = &enc
	default:
		return traffic.ReplayChange{}, errArgs
	}
	if _, err := traffic.ReplayURL("https://h.example/", ch); err != nil {
		return traffic.ReplayChange{}, fmt.Errorf("%w: traffic.replay: path must start with / and have no dot segments and no ? (give query: { name: value }), query no #", scripthost.ErrScript)
	}
	return ch, nil
}

func replayErr(err error) error {
	switch {
	case errors.Is(err, scripthost.ErrScript):
		return err
	case errors.Is(err, traffic.ErrReplayExpired):
		return fmt.Errorf("%w: traffic.replay: the app sent that request more than 15 minutes ago; make it send it again in the app first", scripthost.ErrScript)
	case errors.Is(err, traffic.ErrReplayNoFlow), errors.Is(err, traffic.ErrReplayNotSaved), errors.Is(err, traffic.ErrReplayMethod):
		return fmt.Errorf("%w: traffic.replay: only a decrypted GET or HEAD request the app itself sent in this run can be replayed", scripthost.ErrScript)
	case errors.Is(err, traffic.ErrReplayLimit):
		return fmt.Errorf("%w: traffic.replay: this run replayed %d requests, the most it may", scripthost.ErrScript, traffic.ReplayPerWork)
	case errors.Is(err, traffic.ErrReplayTarget):
		return fmt.Errorf("%w: traffic.replay changes only the path and the query", scripthost.ErrScript)
	case errors.Is(err, traffic.ErrReplayPrivate), errors.Is(err, traffic.ErrReplayRefused):
		return fmt.Errorf("%w: traffic.replay: the app's traffic is not captured now; read the screen instead", scripthost.ErrScript)
	case errors.Is(err, traffic.ErrReplayOff):
		return fmt.Errorf("%w: traffic.replay: the phone cannot replay requests now; read the data from the screen instead", scripthost.ErrScript)
	case errors.Is(err, traffic.ErrReplayLease):
		return fmt.Errorf("%w: traffic.replay: the run no longer holds the app", scripthost.ErrScript)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	}
	return fmt.Errorf("%w: traffic.replay: the phone could not send the request", scripthost.ErrScript)
}

func flowJSON(name string, f traffic.Flow, a []any, schemaArg int, resp bool) (any, error) {
	v, ok := sketch.JSON(sketch.Decoded(f, resp))
	if !ok {
		return nil, fmt.Errorf("%w: %s: the body is not JSON", scripthost.ErrScript, name)
	}
	if len(a) > schemaArg && a[schemaArg] != nil {
		schema, err := json.Marshal(a[schemaArg])
		if err != nil {
			return nil, errArgs
		}
		raw, _ := json.Marshal(v)
		if err := scripthost.Validate(schema, raw, 4<<20); err != nil {
			return nil, fmt.Errorf("%w: %s: the body does not match the schema", scripthost.ErrScript, name)
		}
	}
	return v, nil
}

func argAt(a []any, i int) any {
	if i < len(a) {
		return a[i]
	}
	return nil
}

// testTraffic are the flows of fixtures/traffic.json, of app where they name none, and what they are in words.
func testTraffic(files scripthost.Files, app string) (*traffic.Ring, string) {
	ring := traffic.NewRing(maxTestFlows)
	raw, ok := files[trafficFile]
	if !ok {
		return ring, trafficFile + " is not there; skills_fixture with traffic saves flows of your work in it"
	}
	var recs []struct {
		Method  string          `json:"method"`
		URL     string          `json:"url"`
		Status  int             `json:"status"`
		Package string          `json:"package"`
		Body    json.RawMessage `json:"body"`
		ReqBody string          `json:"reqBody"`
	}
	if json.Unmarshal([]byte(raw), &recs) != nil {
		return ring, trafficFile + " is not a list of { method, url, status, body }"
	}
	recs = recs[:min(len(recs), maxTestFlows)]
	var has []string
	for _, r := range recs {
		host := ""
		if u, err := url.Parse(r.URL); err == nil {
			host = u.Host
		}
		ring.Add(traffic.Flow{
			Work: "test", Package: cmp.Or(r.Package, app), Method: r.Method, URL: r.URL, Host: host, Status: r.Status, Decrypted: true, ReqBody: []byte(r.ReqBody), ReqSize: int64(len(r.ReqBody)),
			RespHead: map[string]string{"content-type": "application/json"}, RespBody: r.Body, RespSize: int64(len(r.Body)),
		})
		if what := fmt.Sprintf("%s %d", sketch.Endpoint(r.Method, host, r.URL), r.Status); !slices.Contains(has, what) {
			has = append(has, what)
		}
	}
	if len(has) == 0 {
		return ring, trafficFile + " is empty"
	}
	return ring, trafficFile + " has: " + firstOf(has, maxNamedFlows)
}

const (
	trafficFile   = "fixtures/traffic.json"
	maxTestFlows  = 256
	maxNamedFlows = 10
)

func firstOf(all []string, most int) string {
	text := strings.Join(all[:min(len(all), most)], ", ")
	if n := len(all) - most; n > 0 {
		text += fmt.Sprintf(" and %d more", n)
	}
	return text
}

func testWork(context.Context) (string, error) { return "test", nil }

func testTrafficModule(files scripthost.Files, app string) scripthost.Module {
	ring, has := testTraffic(files, app)
	src := trafficSource{ring: ring, work: testWork, mark: func() uint64 { return 0 }, granted: []string{"*"}, policy: func(context.Context) fetch.Policy { return fetch.Policy{Allow: []string{"*"}} }, fixtures: has}
	src.replay = src.fixtureReplay
	return trafficModule(src)
}

// fixtureReplay answers a replay in skill tests with the fixture flow of the same method
// and the replayed URL.
func (src trafficSource) fixtureReplay(_ context.Context, work string, id uint64, ch traffic.ReplayChange) (traffic.Flow, error) {
	f, ok := src.ring.Get(id)
	if !ok {
		return traffic.Flow{}, traffic.ErrReplayNoFlow
	}
	u, err := traffic.ReplayURL(f.URL, ch)
	if err != nil {
		return traffic.Flow{}, err
	}
	for _, x := range src.ring.OfWork(work, 0, traffic.RingSize) {
		if x.Method == f.Method && x.URL == u {
			return x, nil
		}
	}
	return traffic.Flow{}, src.unrecorded("traffic.replay", f.Method+" "+safeURL(u))
}
