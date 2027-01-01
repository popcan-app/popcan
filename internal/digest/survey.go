package digest

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
)

const (
	surveyFlows = 3
	surveyReq   = 200
	surveyShape = 600
	surveyLeast = 40
)

type surveyed struct {
	key      string
	n        int
	own      []string
	replays  []string
	codes    []string
	packages []string
	shown    traffic.Flow
}

// Survey is what apps talked to: one endpoint after another, newest first, with its newest flows and the shape of an
// answer. It says also how many endpoints it lists.
func Survey(flows []traffic.Flow, limit, max int) (string, int) {
	var rows []*surveyed
	by := map[string]*surveyed{}
	hidden, static, packages := map[string]int{}, map[string]int{}, map[string]bool{}
	good := func(f traffic.Flow) bool { return f.Status/100 == 2 && len(f.RespBody) > 0 }
	for _, f := range slices.Backward(flows) {
		switch {
		case !f.Decrypted:
			hidden[f.Host]++
			continue
		case isStatic(f):
			static[f.Host]++
			continue
		}
		k := sketch.Endpoint(f.Method, f.Host, f.URL)
		r := by[k]
		if r == nil {
			r = &surveyed{key: k, shown: f}
			by[k] = r
			rows = append(rows, r)
		}
		r.n++
		if f.Package != "" {
			packages[f.Package] = true
		}
		if !good(r.shown) && good(f) {
			r.shown = f
		}
		id := fmt.Sprintf("f%d", f.ID)
		switch {
		case f.Replay && len(r.replays) < surveyFlows:
			r.replays = append(r.replays, id)
		case !f.Replay && len(r.own) < surveyFlows:
			r.own = append(r.own, id)
		}
		if c := status(f); !slices.Contains(r.codes, c) {
			r.codes = append(r.codes, c)
		}
		if !slices.Contains(r.packages, f.Package) {
			r.packages = append(r.packages, f.Package)
		}
	}
	listed := rows[:min(len(rows), limit)]
	var b strings.Builder
	n := 0
	for each := surveyShape; ; each = each * 3 / 4 {
		b.Reset()
		n = 0
		for _, r := range listed {
			t := r.text(each, len(packages) > 1)
			if b.Len()+len(t) > max {
				break
			}
			b.WriteString(t)
			n++
		}
		if n == len(listed) || each < surveyLeast {
			break
		}
	}
	if n < len(rows) {
		fmt.Fprintf(&b, "…+%d older endpoints (host or limit shows them)\n", len(rows)-n)
	}
	fold(&b, "static", static)
	fold(&b, "not decrypted", hidden)
	return b.String(), n
}

func (r *surveyed) text(max int, packages bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s ×%d", sketch.Fit(r.key, 300), r.n)
	if len(r.own) > 0 {
		b.WriteString(" · " + strings.Join(r.own, " "))
	}
	if len(r.replays) > 0 {
		b.WriteString(" · replays " + strings.Join(r.replays, " "))
	}
	fmt.Fprintf(&b, " · %s · %s", strings.Join(r.codes, ","), sketch.Size(int(r.shown.RespSize)))
	if packages && r.packages[0] != "" {
		b.WriteString(" · " + strings.Join(r.packages, " "))
	}
	b.WriteByte('\n')
	if max < surveyLeast {
		return b.String()
	}
	if f := r.shown; f.Method != http.MethodGet && len(f.ReqBody) > 0 {
		req := sketch.Of(sketch.Decoded(f, false), sketch.Options{Samples: true, Max: min(surveyReq, max/2)}).Text
		fmt.Fprintf(&b, "  request %s\n", oneLine(req))
		max -= len(req)
	}
	if resp := sketch.Of(sketch.Decoded(r.shown, true), sketch.Options{Samples: true, Max: max}).Text; resp != "" {
		fmt.Fprintf(&b, "  %s\n", oneLine(resp))
	}
	return b.String()
}

func oneLine(s string) string { return strings.ReplaceAll(s, "\n", " ") }

func status(f traffic.Flow) string {
	if f.Status == 0 {
		return "error"
	}
	return strconv.Itoa(f.Status)
}
