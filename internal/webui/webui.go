package webui

import (
	"compress/gzip"
	"embed"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
)

//go:embed all:static
var static embed.FS

// Handler serves the panel. apps answers the sources of the server apps it may show in a frame and send a form to, or nothing.
func Handler(apps func(r *http.Request) string) http.Handler {
	sub, _ := fs.Sub(static, "static")
	return handler(sub, apps)
}

func handler(sub fs.FS, apps func(r *http.Request) string) http.Handler {
	files := http.FileServerFS(sub)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		framed := ""
		if at := apps(r); at != "" {
			framed = " " + at
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; font-src 'self' data:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; connect-src 'self' ws: wss:; frame-ancestors 'none'; base-uri 'none'; frame-src 'self'"+framed+"; form-action 'self'"+framed)
		if p != "" && p != "index.html" {
			if strings.HasPrefix(p, "assets/") && serveCompressed(w, r, sub, p) {
				return
			}
			if st, err := fs.Stat(sub, p); err == nil && !st.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", immutable)
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				if strings.HasSuffix(p, ".webmanifest") {
					w.Header().Set("Content-Type", "application/manifest+json")
				}
				files.ServeHTTP(w, r)
				return
			}
			if strings.HasPrefix(p, "assets/") || strings.HasPrefix(p, "api/") || p == ".well-known" || strings.HasPrefix(p, ".well-known/") {
				http.NotFound(w, r)
				return
			}
		}
		b, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			b = []byte("<!doctype html><title>Popcan</title><p>The web panel is not built. Run <code>make web</code>.</p>")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(b)
	})
}

const immutable = "public, max-age=31536000, immutable"

var encodings = []struct{ name, ext string }{{"br", ".br"}, {"gzip", ".gz"}}

// serveCompressed answers with the copy the build made of an asset, and unpacks it for a client that takes none.
func serveCompressed(w http.ResponseWriter, r *http.Request, sub fs.FS, p string) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	name, size := p+".gz", int64(-1)
	encoding := ""
	accept := strings.Join(r.Header.Values("Accept-Encoding"), ",")
	for _, e := range encodings {
		if !Accepts(accept, e.name) {
			continue
		}
		if st, err := fs.Stat(sub, p+e.ext); err == nil {
			name, encoding, size = p+e.ext, e.name, st.Size()
			break
		}
	}
	f, err := sub.Open(name)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	body := io.Reader(f)
	if encoding == "" {
		z, err := gzip.NewReader(f)
		if err != nil {
			return false
		}
		body = z
	}
	h := w.Header()
	h.Set("Content-Type", contentType(p))
	h.Set("Cache-Control", immutable)
	h.Set("Vary", "Accept-Encoding")
	if encoding != "" {
		h.Set("Content-Encoding", encoding)
		h.Set("Content-Length", strconv.FormatInt(size, 10))
	}
	if r.Method == http.MethodHead {
		return true
	}
	_, _ = io.Copy(w, body)
	return true
}

func contentType(p string) string {
	if t := mime.TypeByExtension(path.Ext(p)); t != "" {
		return t
	}
	return "application/octet-stream"
}

// Accepts says whether a client takes an encoding, by its Accept-Encoding header.
func Accepts(header, encoding string) bool {
	rest := false
	for part := range strings.SplitSeq(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		name = strings.ToLower(strings.TrimSpace(name))
		if name != encoding && name != "*" {
			continue
		}
		k, v, _ := strings.Cut(strings.TrimSpace(params), "=")
		q, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		ok := !strings.EqualFold(strings.TrimSpace(k), "q") || err == nil && q > 0
		if name == encoding {
			return ok
		}
		rest = ok
	}
	return rest
}
