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
	kept := &fetched{}
	return inParts(Tool{
		Name: "http_fetch", Scope: "net.fetch", Mutates: true,
		Description: "Fetch a URL over HTTP(S), following redirects. HTML comes back as readable text with links as [text](url) unless format is raw, without its menus; other text as is, binary as base64. A long page says where it goes on. The server asks, without cookies; with via browser the phone's Chromium asks, with its own connection and the cookies of the site: for a site that refuses the server or shows more once signed in. Private and local addresses are refused. Errors say which rule refused, the status, or the DNS or TLS failure.",
		Schema: obj(map[string]prop{
			"url":      str("Absolute http or https URL", 2048),
			"via":      enum("Who asks; browser: https only, needs devices.control", "server", "browser"),
			"method":   enum("HTTP method", "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD"),
			"headers":  freeObject("Request headers"),
			"body":     str("Request body", 1<<20),
			"file":     filePart(),
			"fields":   freeObject("Form fields beside file"),
			"format":   enum("", "readable", "raw"),
			"session":  session(),
			"keep":     keep(),
			"maxBytes": integer("Cap in bytes", 1024, maxFetchText),
		}, "url"),
		Kept: func(ctx context.Context, c Caller, args json.RawMessage) bool {
			var in struct {
				fetch.Request
				Via string `json:"via"`
				readWish
			}
			if json.Unmarshal(args, &in) != nil || in.Via == "browser" {
				return false
			}
			_, _, ok := kept.find(kept.key(ctx, c, in.Request), in.goesOn())
			return ok
		},
		Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
			in, err := decode[struct {
				fetch.Request
				Via    string            `json:"via"`
				Keep   agenttools.Keep   `json:"keep"`
				Format string            `json:"format"`
				File   *fetch.FileAsk    `json:"file"`
				Fields map[string]string `json:"fields"`
				readWish
			}](args)
			if err != nil {
				return Result{}, err
			}
			if in.Session, err = agenttools.NewSession(in.Session.Name, in.Keep); err != nil {
				return Result{}, err
			}
			if in.File != nil {
				if in.Via == "browser" || d.Files == nil {
					return Result{}, fmt.Errorf("%w: a file of the phone goes with a request of the server, without via browser", agenttools.ErrInvalid)
				}
				if !c.can("files.read") {
					return Result{}, fmt.Errorf("%w: file needs files.read", ErrDenied)
				}
				in.File.Fields = in.Fields
				done, err := in.AttachPhone(ctx, d.Files, 0, *in.File)
				if err != nil {
					return Result{}, err
				}
				defer done()
			}
			if in.Via != "browser" {
				if in.Session.Name != "" {
					return Result{}, fetch.ErrSession
				}
				key := kept.key(ctx, c, in.Request)
				if resp, age, ok := kept.find(key, in.goesOn()); ok && d.Fetch.Allowed(ctx, resp.URL) == nil && d.Fetch.Allowed(ctx, in.URL) == nil {
					in.age = age
					return fetchResult(c, d.Mask, resp, "", in.Format, in.readWish)
				}
				resp, err := d.Fetch.Do(ctx, in.Request)
				if err != nil {
					return Result{}, err
				}
				kept.keep(key, resp)
				if wired && d.screenText(ctx) {
					resp.Hint = nextTry(ctx, browser, resp, c)
				}
				return fetchResult(c, d.Mask, resp, "", in.Format, in.readWish)
			}
			if !c.can("devices.control") {
				return Result{}, fmt.Errorf("%w: via browser needs devices.control", ErrDenied)
			}
			if !d.screenText(ctx) {
				return Result{}, ErrScreenText
			}
			if in.Format == "raw" {
				in.Request.MaxBytes = maxHeld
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
			return fetchResult(c, d.Mask, resp, in.Session.Name, in.Format, in.readWish)
		},
	})
}

func filePart() prop {
	return object("A file of the phone in place of body, up to 64 MiB; you need not read it. With field it is a part of a form, beside fields", map[string]prop{
		"path": str("", 4096), "field": str("", 100), "name": str("", 200), "type": str("", 100), "profile": integer("", 0, 999),
	}, "path")
}

func nextTry(ctx context.Context, b fetch.Browser, resp fetch.Response, c Caller) string {
	if !c.can("devices.control") || !strings.HasPrefix(resp.URL, "https:") {
		return ""
	}
	return fetch.Hint(ctx, b, resp.Status)
}
