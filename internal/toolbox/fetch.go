package toolbox

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/work"
)

func fetchTool(d Deps) Tool {
	browser, wired := d.Web.(fetch.Browser)
	return Tool{
		Name: "http_fetch", Scope: "net.fetch", Mutates: true,
		Description: "Fetch a URL over HTTP(S), following redirects. HTML comes back as readable text with links as [text](url) unless format is raw; other text as is, binary as base64. The server asks, without cookies; with via browser the phone's Chromium asks, with its own connection and the cookies of the site: for a site that refuses the server or shows more once signed in. Private and local addresses are refused. Errors say which rule refused, the status, or the DNS or TLS failure.",
		Schema: obj(map[string]prop{
			"url":      str("Absolute http or https URL", 2048),
			"via":      enum("Who asks; browser: https only, needs devices.control", "server", "browser"),
			"method":   enum("HTTP method", "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD"),
			"headers":  freeObject("Request headers"),
			"body":     str("Request body", 1<<20),
			"format":   enum("readable (default): HTML as text with links; raw: the body as sent", "readable", "raw"),
			"session":  session(),
			"keep":     keep(),
			"maxBytes": integer("Cap of the returned body in bytes", 1024, maxFetchText),
		}, "url"),
		Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
			in, err := decode[struct {
				fetch.Request
				Via      string          `json:"via"`
				Keep     agenttools.Keep `json:"keep"`
				Format   string          `json:"format"`
				MaxBytes int             `json:"maxBytes"`
			}](args)
			if err != nil {
				return Result{}, err
			}
			if in.Session, err = agenttools.NewSession(in.Session.Name, in.Keep); err != nil {
				return Result{}, err
			}
			if in.Via != "browser" {
				if in.Session.Name != "" {
					return Result{}, fetch.ErrSession
				}
				resp, err := d.Fetch.Do(ctx, in.Request)
				if err != nil {
					return Result{}, err
				}
				if wired && d.screenText(ctx) {
					resp.Hint = nextTry(ctx, browser, resp, c)
				}
				return fetchResult(resp, "", in.Format, in.MaxBytes)
			}
			if !c.can("devices.control") {
				return Result{}, fmt.Errorf("%w: via browser needs devices.control", ErrDenied)
			}
			if !d.screenText(ctx) {
				return Result{}, ErrScreenText
			}
			if in.Format == "raw" {
				in.Request.MaxBytes = int64(fetchLimit(in.MaxBytes))
			}
			if _, ok := work.From(ctx); !ok && d.Works != nil {
				if w, _, ok := d.Works.Holding(c.key(), nil); ok {
					ctx = work.With(ctx, w)
				}
			}
			resp, err := d.Fetch.ViaBrowser(ctx, browser, in.Request)
			if err != nil {
				return Result{}, err
			}
			return fetchResult(resp, in.Session.Name, in.Format, in.MaxBytes)
		},
	}
}

func nextTry(ctx context.Context, b fetch.Browser, resp fetch.Response, c Caller) string {
	if !c.can("devices.control") || !strings.HasPrefix(resp.URL, "https:") {
		return ""
	}
	return fetch.Hint(ctx, b, resp.Status)
}

func fetchLimit(maxBytes int) int {
	if maxBytes <= 0 {
		maxBytes = defaultFetchText
	}
	return min(maxBytes, maxFetchText)
}
