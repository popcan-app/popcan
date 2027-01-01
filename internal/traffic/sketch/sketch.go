package sketch

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"mime"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/traffic/decode"
)

const (
	MaxContract = 1200
	MaxLine     = 140
	maxEvents   = 50
)

// Options pick how much of a body's contract to show.
type Options struct {
	Samples  bool
	Presence bool
	Depth    int
	Max      int
}

func (o Options) internal() opts {
	d := o.Depth
	if d <= 0 || d > maxDepth+1 {
		d = maxDepth + 1
	}
	limit := 64 << 10
	if o.Max > 0 {
		limit = o.Max + 64
	}
	return opts{samples: o.Samples, presence: o.Presence, depth: d, limit: limit}
}

// Contract is a body's sketch and the hash of its shape without samples.
type Contract struct {
	Kind  string `json:"kind"`
	Text  string `json:"text"`
	Shape string `json:"shape,omitempty"`
}

// Part is one decoded side of a flow.
type Part struct {
	Body        []byte
	ContentType string
	Encoding    string
	Truncated   bool
	Err         error
}

// Decoded undoes the content encoding of a flow's request or response body.
func Decoded(f traffic.Flow, resp bool) Part {
	h, b := f.ReqHead, f.ReqBody
	if resp {
		h, b = f.RespHead, f.RespBody
	}
	r, err := decode.Body(b, Header(h, "content-encoding"), f.Truncated)
	return Part{Body: r.Body, ContentType: Header(h, "content-type"), Encoding: r.Encoding, Truncated: r.Truncated, Err: err}
}

func Header(h map[string]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

func mediaType(ct string) string {
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil {
		mt, _, _ = strings.Cut(strings.ToLower(ct), ";")
	}
	return strings.TrimSpace(mt)
}

func isJSON(mt string, b []byte) bool {
	if mt == "application/json" || strings.HasSuffix(mt, "+json") || mt == "text/json" {
		return true
	}
	t := bytes.TrimSpace(b)
	return (mt == "" || mt == "text/plain" || mt == "application/octet-stream") && len(t) > 0 && (t[0] == '{' || t[0] == '[')
}

func parseJSON(b []byte) (any, bool) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return nil, false
	}
	return v, true
}

// Of sketches one body.
func Of(p Part, o Options) Contract {
	if p.Err != nil {
		return Contract{Kind: "binary", Text: fmt.Sprintf("undecodable %s %s", p.Encoding, Size(len(p.Body)))}
	}
	if len(p.Body) == 0 {
		return Contract{Kind: "empty"}
	}
	mt := mediaType(p.ContentType)
	var c Contract
	switch {
	case isJSON(mt, p.Body):
		if v, ok := parseJSON(p.Body); ok {
			c = shapeOf([]any{v}, o, "json")
		} else {
			c = Contract{Kind: "json", Text: "json (cut) " + Size(len(p.Body))}
		}
	case mt == "application/x-ndjson" || mt == "application/jsonl" || mt == "text/event-stream":
		c = events(p.Body, mt, o)
	case mt == "application/x-www-form-urlencoded":
		c = form(string(p.Body), o)
	case mt == "text/html" || mt == "application/xhtml+xml":
		c = Contract{Kind: "html", Text: fmt.Sprintf("html %q %s", cut(title(p.Body), 60), Size(len(p.Body)))}
	case strings.HasPrefix(mt, "image/"):
		c = Contract{Kind: "image", Text: mt + " " + Size(len(p.Body))}
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(p.Body)); err == nil {
			c.Text = fmt.Sprintf("%s %d×%d %s", mt, cfg.Width, cfg.Height, Size(len(p.Body)))
		}
	case strings.HasPrefix(mt, "text/") || mt == "application/javascript" || mt == "application/xml":
		if utf8.Valid(p.Body) {
			c = Contract{Kind: "text", Text: fmt.Sprintf("%s %q %s", mt, cut(strings.Join(strings.Fields(string(p.Body[:min(len(p.Body), 400)])), " "), sampleRunes), Size(len(p.Body)))}
			break
		}
		fallthrough
	default:
		c = Contract{Kind: "binary", Text: fmt.Sprintf("binary %s %s", cmpOr(mt, "?"), Size(len(p.Body)))}
	}
	if p.Truncated {
		c.Text += " …truncated"
	}
	c.Text = Fit(c.Text, o.Max)
	return c
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func shapeOf(values []any, o Options, kind string) Contract {
	s := &shape{}
	b := &builder{}
	for _, v := range values {
		b.add(s, v, "", 0)
	}
	in := o.internal()
	if o.Max > 0 && o.Depth == 0 {
		in.limit = 0
		return Contract{Kind: kind, Text: s.fit(in, 0, o.Max), Shape: hash(s)}
	}
	var sb strings.Builder
	s.render(&sb, in, 0)
	return Contract{Kind: kind, Text: sb.String(), Shape: hash(s)}
}

// OfValue sketches a parsed JSON value, such as what Select found.
func OfValue(v any, o Options) Contract {
	c := shapeOf([]any{v}, o, "json")
	c.Text = Fit(c.Text, o.Max)
	return c
}

// Merge sketches the bodies of many flows of one endpoint as one contract; with
// Presence, optional fields show how often they appeared.
func Merge(parts []Part, o Options) Contract {
	var vals []any
	for _, p := range parts {
		if p.Err != nil || !isJSON(mediaType(p.ContentType), p.Body) {
			continue
		}
		if v, ok := parseJSON(p.Body); ok {
			vals = append(vals, v)
		}
	}
	if len(vals) == 0 {
		if len(parts) == 0 {
			return Contract{Kind: "empty"}
		}
		return Of(parts[len(parts)-1], o)
	}
	c := shapeOf(vals, o, "json")
	c.Text = Fit(fmt.Sprintf("%d× %s", len(vals), c.Text), o.Max)
	return c
}

func events(b []byte, mt string, o Options) Contract {
	var vals []any
	n := 0
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if mt == "text/event-stream" {
			d, ok := strings.CutPrefix(line, "data:")
			if !ok {
				continue
			}
			line = strings.TrimSpace(d)
		}
		if line == "" {
			continue
		}
		n++
		if len(vals) < maxEvents {
			if v, ok := parseJSON([]byte(line)); ok {
				vals = append(vals, v)
			}
		}
	}
	if len(vals) == 0 {
		return Contract{Kind: "events", Text: fmt.Sprintf("%s %d events %s", mt, n, Size(len(b)))}
	}
	c := shapeOf(vals[:1], o, "events")
	c.Text = fmt.Sprintf("%d events of %s", n, c.Text)
	return c
}

func form(s string, o Options) Contract {
	q, err := url.ParseQuery(s)
	if err != nil {
		return Contract{Kind: "form", Text: "form " + Size(len(s))}
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for i, k := range keys {
		if i >= maxKeys {
			parts = append(parts, fmt.Sprintf("…+%d keys", len(keys)-maxKeys))
			break
		}
		v := q.Get(k)
		switch {
		case SecretKey(k) || SecretValue(v):
			v = Redacted
		case o.Samples:
			v = cut(v, sampleRunes)
		default:
			v = ""
		}
		if v == "" {
			parts = append(parts, fieldName(k))
		} else {
			parts = append(parts, fieldName(k)+"="+v)
		}
	}
	return Contract{Kind: "form", Text: "form{" + strings.Join(parts, ", ") + "}"}
}

var titleRE = regexp.MustCompile(`(?is)<title[^>]*>([^<]{0,300})`)

func title(b []byte) string {
	m := titleRE.FindSubmatch(b[:min(len(b), 64<<10)])
	if m == nil {
		return ""
	}
	return strings.Join(strings.Fields(string(m[1])), " ")
}

// Size is a byte count for people: 512B, 12.4KB, 3.1MB.
func Size(n int) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%dB", n)
	case n < 1000*1000:
		return fmt.Sprintf("%.1fKB", float64(n)/1000)
	}
	return fmt.Sprintf("%.1fMB", float64(n)/1e6)
}

// Fit cuts s to at most max bytes on a rune boundary, ending in an ellipsis.
func Fit(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	const tail = "…"
	s = s[:max-len(tail)]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + tail
}
