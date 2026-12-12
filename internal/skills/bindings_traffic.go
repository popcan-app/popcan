package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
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
	Ms          int64  `json:"ms"`
}

func viewFlow(f traffic.Flow) FlowView {
	p := ""
	if u, err := url.Parse(f.URL); err == nil {
		p = u.Path
	}
	return FlowView{
		ID: f.ID, Method: f.Method, URL: f.URL, Host: f.Host, Path: p, Endpoint: sketch.Endpoint(f.Method, f.Host, f.URL), Status: f.Status, Package: f.Package,
		ContentType: sketch.Header(f.RespHead, "content-type"), ReqSize: f.ReqSize, RespSize: f.RespSize, Decrypted: f.Decrypted, Ms: f.Duration.Milliseconds(),
	}
}

type flowFilter struct {
	Host    string `json:"host"`
	Path    string `json:"path"`
	Method  string `json:"method"`
	Package string `json:"package"`
	Status  any    `json:"status"`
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
// under, and the mark new flows count from.
type trafficSource struct {
	ring *traffic.Ring
	work func(ctx context.Context) (string, error)
	mark func() uint64
}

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
		f, ok := src.ring.Get(id)
		if id == 0 || !ok || f.Work != wk {
			return traffic.Flow{}, fmt.Errorf("%w: no such flow in this run", scripthost.ErrScript)
		}
		return f, nil
	}
	fn := func(f func(ctx context.Context, a []any) (any, error)) scripthost.Func {
		return scripthost.Func{Need: "traffic", Call: f}
	}
	return scripthost.Module{
		"mark": fn(func(context.Context, []any) (any, error) { return src.mark(), nil }),
		"since": fn(func(ctx context.Context, a []any) (any, error) {
			var q flowFilter
			if len(a) > 1 && a[1] != nil {
				if err := into(a, 1, &q); err != nil {
					return nil, err
				}
			}
			fs, err := flowsAfter(ctx, uint64(max(0, optNum(a, 0))), q, maxSinceFlows)
			out := make([]FlowView, 0, len(fs))
			for _, f := range fs {
				out = append(out, viewFlow(f))
			}
			return out, err
		}),
		"wait": fn(func(ctx context.Context, a []any) (any, error) {
			var q flowFilter
			if len(a) > 0 && a[0] != nil {
				if err := into(a, 0, &q); err != nil {
					return nil, err
				}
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
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-deadline.C:
					return nil, fmt.Errorf("%w: traffic.wait: no matching flow in %s; the action did not make the app send it, or the app's traffic is not captured", scripthost.ErrScript, wait)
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
			if !f.Decrypted {
				return nil, fmt.Errorf("%w: traffic.json: the flow to %s was not decrypted (the app pins its certificate there, or its traffic is not captured); read the screen instead", scripthost.ErrScript, f.Host)
			}
			v, ok := sketch.JSON(sketch.Decoded(f, part != "req"))
			if !ok {
				return nil, fmt.Errorf("%w: traffic.json: the body is not JSON", scripthost.ErrScript)
			}
			if len(a) > 1 && a[1] != nil {
				schema, err := json.Marshal(a[1])
				if err != nil {
					return nil, errArgs
				}
				raw, _ := json.Marshal(v)
				if err := scripthost.Validate(schema, raw, 4<<20); err != nil {
					return nil, fmt.Errorf("%w: traffic.json: the body does not match the schema", scripthost.ErrScript)
				}
			}
			return v, nil
		}),
		"capture": {Need: "traffic", JS: captureJS},
	}
}

func argAt(a []any, i int) any {
	if i < len(a) {
		return a[i]
	}
	return nil
}

func testRing(files scripthost.Files) *traffic.Ring {
	raw, ok := files["fixtures/traffic.json"]
	if !ok {
		return nil
	}
	var recs []struct {
		Method string          `json:"method"`
		URL    string          `json:"url"`
		Status int             `json:"status"`
		Body   json.RawMessage `json:"body"`
	}
	if json.Unmarshal([]byte(raw), &recs) != nil {
		return nil
	}
	ring := traffic.NewRing(256)
	for i, r := range recs {
		if i >= 256 {
			break
		}
		host := ""
		if u, err := url.Parse(r.URL); err == nil {
			host = u.Host
		}
		ring.Add(traffic.Flow{
			Work: "test", Method: r.Method, URL: r.URL, Host: host, Status: r.Status, Decrypted: true,
			RespHead: map[string]string{"content-type": "application/json"}, RespBody: r.Body, RespSize: int64(len(r.Body)),
		})
	}
	return ring
}

func testWork(context.Context) (string, error) { return "test", nil }

func testTrafficModule(files scripthost.Files) scripthost.Module {
	return trafficModule(trafficSource{ring: testRing(files), work: testWork, mark: func() uint64 { return 0 }})
}
