package door

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

const (
	scriptPath = ownPath + "/c.js"
	// maxBefore is how much of a page may stand before the script.
	maxBefore = 64 << 10
)

// script makes a page see and set the cookies of its own app alone, under the names it knows. Its tag stands in the page,
// where no neighbour can read it, and not here. A page that forbids its referrer in a <meta> would send its forms with
// Origin: null, so that becomes same-origin, as in the head of an answer (sameOriginReferrer).
const script = `(() => {
  const own = document.currentScript, apart = own && "apart" in own.dataset, tag = own && own.dataset.tag, done = Symbol.for("popcan.cookies")
  if (own) own.remove()
  if ((!tag && !apart) || window[done]) return
  window[done] = true
  const named = (all) => {
    for (const m of all) {
      if (m.name.toLowerCase() === "referrer" && /^\s*(?:no-referrer|never)\s*$/i.test(m.content)) m.content = "same-origin"
    }
  }
  const metas = document.getElementsByTagName("meta")
  named(metas)
  new MutationObserver(() => named(metas)).observe(document, { childList: true, subtree: true, attributes: true, attributeFilter: ["name", "content"] })
  const more = apart ? "; Secure; SameSite=None; Partitioned" : ""
  const all = Object.getOwnPropertyDescriptor(Document.prototype, "cookie")
  const foreign = /;\s*(?:domain(?:\s*=[^;]*)?|secure(?:\s*=[^;]*)?|partitioned(?:\s*=[^;]*)?|samesite\s*=\s*none)\s*(?=;|$)/gi
  Object.defineProperty(Document.prototype, "cookie", {
    configurable: true,
    enumerable: true,
    get() {
      return all.get.call(this).split("; ").filter((c) => c.startsWith(tag)).map((c) => c.slice(tag.length)).join("; ")
    },
    set(line) {
      const own = String(line).trimStart().replace(foreign, "")
      all.set.call(this, tag + (apart ? own.replace(/;\s*samesite(?:\s*=[^;]*)?\s*(?=;|$)/gi, "") : own) + more)
    },
  })
})()
`

func sendScript(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Cache-Control", "private, max-age=3600")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	_, _ = io.WriteString(w, script)
}

var nonceOf = regexp.MustCompile(`(?i)'nonce-([a-z0-9+/_=-]+)'`)

// scriptNonce is what the policy of a page asks of its scripts, if it is a nonce.
func scriptNonce(policies []string) string {
	for _, policy := range policies {
		rules := map[string]string{}
		for rule := range strings.SplitSeq(policy, ";") {
			name, sources, _ := strings.Cut(strings.TrimSpace(rule), " ")
			if name = strings.ToLower(name); rules[name] == "" {
				rules[name] = sources
			}
		}
		for _, name := range []string{"script-src-elem", "script-src", "default-src"} {
			if rules[name] == "" {
				continue
			}
			if m := nonceOf.FindStringSubmatch(rules[name]); m != nil {
				return m[1]
			}
			break
		}
	}
	return ""
}

// opensPage says whether a browser shows the answer as a page. Over plain http it says so in Accept alone.
func opensPage(h http.Header) bool {
	mode := h.Get("Sec-Fetch-Mode")
	return (mode == "" || mode == "navigate") && strings.Contains(h.Get("Accept"), "text/html") && h.Get("X-Requested-With") == ""
}

// withScript puts the script into an answer that is a page. No page is kept for later, since its tag is of one person.
func withScript(res *http.Response, g gate) {
	h := res.Header
	kind, more, _ := strings.Cut(strings.ToLower(h.Get("Content-Type")), ";")
	if strings.TrimSpace(kind) != "text/html" {
		return
	}
	h.Del("Etag")
	h.Del("Last-Modified")
	if !strings.Contains(h.Get("Cache-Control"), "no-store") {
		h.Set("Cache-Control", "private, no-cache")
	}
	coding := strings.ToLower(strings.TrimSpace(h.Get("Content-Encoding")))
	packed := coding == "gzip" || coding == "x-gzip"
	if !g.shown || !packed && coding != "" && coding != "identity" || strings.Contains(more, "utf-16") || res.Request.Method == http.MethodHead ||
		res.StatusCode == http.StatusNoContent || res.StatusCode == http.StatusPartialContent || res.StatusCode == http.StatusNotModified {
		return
	}
	h.Del("Content-Length")
	h.Del("Content-Encoding")
	h.Del("Accept-Ranges")
	res.ContentLength = -1
	tag := `<script src="` + scriptPath + `" data-tag="` + g.tags.seen + `"`
	if g.inside {
		tag += " data-apart"
	}
	if nonce := scriptNonce(h.Values("Content-Security-Policy")); nonce != "" {
		tag += ` nonce="` + nonce + `"`
	}
	res.Body = &scripted{from: res.Body, packed: packed, tag: tag + "></script>"}
}

// scripted reads no further than it must before it hands on what is there, so a page that comes in pieces stays one.
type scripted struct {
	from   io.ReadCloser
	packed bool
	tag    string
	out    io.Reader
}

func (s *scripted) Read(b []byte) (int, error) {
	if s.out == nil {
		in := io.Reader(s.from)
		if s.packed {
			z, err := gzip.NewReader(in)
			if errors.Is(err, io.EOF) {
				return 0, io.EOF
			}
			if err != nil {
				return 0, err
			}
			in = z
		}
		s.out = insert(in, s.tag)
	}
	return s.out.Read(b)
}

func (s *scripted) Close() error { return s.from.Close() }

// insert puts tag at the start of the head of a page, or where a browser would make one. What begins with words is no page:
// many apps answer a script so and call it one.
func insert(in io.Reader, tag string) io.Reader {
	z := html.NewTokenizer(in)
	z.SetMaxBuf(maxBefore)
	var before []byte
	for len(before) < maxBefore {
		kind := z.Next()
		raw := bytes.Clone(z.Raw())
		if kind == html.ErrorToken {
			rest := slices.Concat(raw, z.Buffered())
			if err := z.Err(); !errors.Is(err, io.EOF) && !errors.Is(err, html.ErrBufferExceeded) {
				in = failed{err}
			}
			if len(before)+len(rest) == 0 {
				return in
			}
			return io.MultiReader(bytes.NewReader(before), strings.NewReader(tag), bytes.NewReader(rest), in)
		}
		name, _ := z.TagName()
		head := kind == html.StartTagToken && string(name) == "head"
		if head || kind == html.CommentToken || kind == html.DoctypeToken || kind == html.StartTagToken && string(name) == "html" ||
			kind == html.TextToken && len(bytes.Trim(raw, " \t\r\n\f\ufeff")) == 0 {
			before = append(before, raw...)
			if !head {
				continue
			}
			raw = nil
		} else if kind == html.TextToken && len(bytes.TrimSpace(before)) == 0 {
			tag = ""
		}
		return io.MultiReader(bytes.NewReader(before), strings.NewReader(tag), bytes.NewReader(slices.Concat(raw, z.Buffered())), in)
	}
	return io.MultiReader(bytes.NewReader(before), strings.NewReader(tag), bytes.NewReader(z.Buffered()), in)
}

type failed struct{ error }

func (f failed) Read([]byte) (int, error) { return 0, f.error }
