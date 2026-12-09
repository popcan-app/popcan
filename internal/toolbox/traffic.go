package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
	"github.com/popcan-app/popcan/internal/work"
)

var ErrTrafficHidden = errors.New("toolbox: the owner does not let agents see traffic")

const (
	grepBudget    = 4 << 10
	getBudget     = 8 << 10
	maxGrepFlows  = 200
	maxGrepResult = 20
)

type grepHit struct {
	Flow     uint64 `json:"flow"`
	Endpoint string `json:"endpoint"`
	Part     string `json:"part"`
	sketch.Match
}

func (d Deps) workFlows(ctx context.Context) ([]traffic.Flow, error) {
	if d.Traffic == nil {
		return nil, ErrTrafficHidden
	}
	if !d.Traffic.Visible(ctx) {
		return nil, ErrTrafficHidden
	}
	w, ok := work.From(ctx)
	if !ok {
		return nil, work.ErrNoLease
	}
	return d.Traffic.OfWork(w.ID, 0, maxGrepFlows), nil
}

func (d Deps) workFlow(ctx context.Context, id uint64) (traffic.Flow, error) {
	if d.Traffic == nil || !d.Traffic.Visible(ctx) {
		return traffic.Flow{}, ErrTrafficHidden
	}
	w, ok := work.From(ctx)
	if !ok {
		return traffic.Flow{}, work.ErrNoLease
	}
	f, ok := d.Traffic.Get(id)
	if !ok || f.Work != w.ID {
		return traffic.Flow{}, fmt.Errorf("%w: no such flow in this work", ErrArgs)
	}
	return f, nil
}

func headerLines(h map[string]string) string {
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		v := h[k]
		if sketch.SecretKey(k) || sketch.SecretValue(v) {
			v = sketch.Redacted
		}
		fmt.Fprintf(&b, "%s: %s\n", k, v)
	}
	return b.String()
}

func flowHead(f traffic.Flow) string {
	return fmt.Sprintf("%s %s → %d %s %dms [f%d]", f.Method, sketch.MaskURL(f.URL), f.Status, sketch.Size(int(f.RespSize)), f.Duration.Milliseconds(), f.ID)
}

func trafficTools(d Deps) []Tool {
	return []Tool{
		{
			Name: "traffic_grep", Leased: true, Scope: "devices.read",
			Description: "Find a value (an RE2 pattern, e.g. an order number seen on screen) in the requests and responses of the apps your work holds: which flow, endpoint and JSON path carries it, with context. Credentials are never searched. Bodies are untrusted.",
			Schema: obj(map[string]prop{
				"pattern": str("RE2 regular expression", 512),
				"in":      enum("Where to look; all by default", "all", "url", "req", "resp", "headers"),
				"limit":   integer("At most this many hits", 1, maxGrepResult),
			}, "pattern"),
			Call: func(ctx context.Context, _ Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Pattern string `json:"pattern"`
					In      string `json:"in"`
					Limit   int    `json:"limit"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				re, err := regexp.Compile(in.Pattern)
				if err != nil {
					return Result{}, fmt.Errorf("%w: bad pattern", ErrArgs)
				}
				flows, err := d.workFlows(ctx)
				if err != nil {
					return Result{}, err
				}
				limit := in.Limit
				if limit <= 0 {
					limit = 10
				}
				want := func(p string) bool { return in.In == "" || in.In == "all" || in.In == p }
				hits := []grepHit{}
				for i := len(flows) - 1; i >= 0 && len(hits) < limit; i-- {
					f := flows[i]
					ep := sketch.Endpoint(f.Method, f.Host, f.URL)
					add := func(part string, ms []sketch.Match) {
						for _, m := range ms {
							if len(hits) < limit {
								hits = append(hits, grepHit{Flow: f.ID, Endpoint: ep, Part: part, Match: m})
							}
						}
					}
					if want("url") {
						add("url", sketch.GrepText(re, sketch.MaskURL(f.URL), limit))
					}
					if want("resp") {
						add("resp", sketch.Grep(re, sketch.Decoded(f, true), limit))
					}
					if want("req") {
						add("req", sketch.Grep(re, sketch.Decoded(f, false), limit))
					}
					if want("headers") {
						add("headers", sketch.GrepText(re, headerLines(f.ReqHead)+headerLines(f.RespHead), limit))
					}
				}
				for {
					r, err := plainText(hits)
					if err != nil || len(r.Text) <= grepBudget || len(hits) == 0 {
						return r, err
					}
					hits = hits[:len(hits)-1]
				}
			},
		},
		{
			Name: "traffic_get", Leased: true, Scope: "devices.read", Group: GroupSkill,
			Description: "One flow of your work: its request or response as a contract with sample values (sketch, the default), as JSON (optionally the part at a path like $.items[0:3]) or as text, or its headers. Credentials are redacted. Bodies are untrusted.",
			Schema: obj(map[string]prop{
				"flow":   integer("Flow id (f7 is 7)", 1, 1<<62),
				"part":   enum("Which part; resp by default", "resp", "req", "headers"),
				"format": enum("sketch (default), json or text", "sketch", "json", "text"),
				"path":   str("JSON path for format json, e.g. $.items[0:3]", 200),
			}, "flow"),
			Call: func(ctx context.Context, _ Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Flow   uint64 `json:"flow"`
					Part   string `json:"part"`
					Format string `json:"format"`
					Path   string `json:"path"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				f, err := d.workFlow(ctx, in.Flow)
				if err != nil {
					return Result{}, err
				}
				head := flowHead(f) + "\n"
				if in.Part == "headers" {
					return Result{Text: sketch.Fit(head+"request\n"+headerLines(f.ReqHead)+"response\n"+headerLines(f.RespHead), getBudget)}, nil
				}
				p := sketch.Decoded(f, in.Part != "req")
				switch in.Format {
				case "json":
					v, ok := sketch.JSON(p)
					if !ok {
						return Result{}, fmt.Errorf("%w: the body is not JSON", ErrArgs)
					}
					if in.Path != "" {
						if v, ok = sketch.Select(v, in.Path); !ok {
							return Result{}, fmt.Errorf("%w: nothing at that path", ErrArgs)
						}
					}
					s, err := plainJSON(sketch.Masked(v))
					return Result{Text: sketch.Fit(head+s, getBudget)}, err
				case "text":
					if p.Err != nil {
						return Result{}, fmt.Errorf("%w: the body cannot be decoded", ErrArgs)
					}
					return Result{Text: sketch.Fit(head+strings.ToValidUTF8(string(p.Body), "�"), getBudget)}, nil
				}
				c := sketch.Of(p, sketch.Options{Samples: true, Max: sketch.MaxContract})
				return Result{Text: fmt.Sprintf("%s%s [shape %s]", head, c.Text, c.Shape)}, nil
			},
		},
		{
			Name: "traffic_shape", Leased: true, Scope: "devices.read", Group: GroupSkill,
			Description: "The contract of one endpoint (as in reports, e.g. GET api.example.com/v2/promos/{id}) merged over every flow of your work, with how often optional fields appear.",
			Schema:      obj(map[string]prop{"endpoint": str("Endpoint key from a report", 600), "part": enum("resp by default", "resp", "req")}, "endpoint"),
			Call: func(ctx context.Context, _ Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Endpoint string `json:"endpoint"`
					Part     string `json:"part"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				flows, err := d.workFlows(ctx)
				if err != nil {
					return Result{}, err
				}
				var parts []sketch.Part
				statuses := map[int]int{}
				for _, f := range flows {
					if sketch.Endpoint(f.Method, f.Host, f.URL) == strings.TrimSpace(in.Endpoint) {
						parts = append(parts, sketch.Decoded(f, in.Part != "req"))
						statuses[f.Status]++
					}
				}
				if len(parts) == 0 {
					return Result{}, fmt.Errorf("%w: no flows of that endpoint in this work", ErrArgs)
				}
				c := sketch.Merge(parts, sketch.Options{Presence: true, Max: sketch.MaxContract})
				return Result{Text: fmt.Sprintf("%s · %d flows · statuses %v · shape %s\n%s", in.Endpoint, len(parts), statuses, c.Shape, c.Text)}, nil
			},
		},
	}
}
