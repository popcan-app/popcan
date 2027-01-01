package skills

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/agenttools/images"
	"github.com/popcan-app/popcan/internal/agenttools/terminal"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/pagedef"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

const MaxRequestsPerRun = 50

var errArgs = fmt.Errorf("%w: bad arguments", scripthost.ErrScript)

func str(args []any, i int) (string, error) {
	if i >= len(args) {
		return "", errArgs
	}
	s, ok := args[i].(string)
	if !ok {
		return "", errArgs
	}
	return s, nil
}

func optStr(args []any, i int) string {
	if i >= len(args) {
		return ""
	}
	s, _ := args[i].(string)
	return s
}

func num(args []any, i int) (int, error) {
	if i >= len(args) {
		return 0, errArgs
	}
	f, ok := args[i].(float64)
	if !ok || f != float64(int(f)) || f < -1e9 || f > 1e9 {
		return 0, errArgs
	}
	return int(f), nil
}

func optNum(args []any, i int) int {
	n, _ := num(args, i)
	return n
}

func into(args []any, i int, v any) error {
	if i >= len(args) {
		return errArgs
	}
	b, err := json.Marshal(args[i])
	if err != nil {
		return errArgs
	}
	switch err = json.Unmarshal(b, v); {
	case errors.Is(err, agenttools.ErrInvalid):
		return toolErr(err)
	case err != nil:
		return errArgs
	}
	return nil
}

func intoWidget(args []any, i int, v any) error {
	if i >= len(args) {
		return errArgs
	}
	b, err := json.Marshal(args[i])
	if err != nil {
		return errArgs
	}
	return toolErr(widgetdef.Decode(b, v))
}

func toolErr(err error) error {
	if err == nil {
		return nil
	}
	for _, k := range []error{scripthost.ErrScript, scripthost.ErrCapability, scripthost.ErrTooLarge, scripthost.ErrTimeout} {
		if errors.Is(err, k) {
			return err
		}
	}
	if errors.Is(err, widgets.ErrInvalid) || errors.Is(err, pagedef.ErrInvalid) || errors.Is(err, agenttools.ErrRejected) || errors.Is(err, agenttools.ErrInvalid) ||
		errors.Is(err, agentdata.ErrInvalid) || errors.Is(err, agentdata.ErrDenied) || errors.Is(err, agentdata.ErrTooLarge) || errors.Is(err, agentdata.ErrFailed) {
		return fmt.Errorf("%w: %s", scripthost.ErrScript, errtext.Of(err))
	}
	for _, k := range []error{
		agenttools.ErrUnavailable, agenttools.ErrUnsupported, agenttools.ErrNotFound, agenttools.ErrInvalid, agenttools.ErrDenied, agenttools.ErrTooLarge,
		agentdata.ErrDenied, agentdata.ErrInvalid, agentdata.ErrNotFound, agentdata.ErrTooLarge, widgets.ErrForbidden, widgets.ErrInvalid, widgets.ErrNotFound, widgets.ErrTooMany,
		assets.ErrInvalid, assets.ErrTooLarge, assets.ErrNotFound, assets.ErrTooMany,
	} {
		if errors.Is(err, k) {
			return withCause(fmt.Errorf("%w: %s", scripthost.ErrScript, errtext.Plain(ownWords(err, k))), err)
		}
	}
	return withCause(fmt.Errorf("%w: host call failed", scripthost.ErrScript), err)
}

func appGranted(granted []string, pkg string) bool {
	return slices.Contains(granted, "apps:"+pkg) || slices.Contains(granted, "apps:*") || slices.Contains(granted, "*")
}

var maxScreenshotBytes = scripthost.DefaultLimits().MaxValueBytes*3/4 - 4<<10

func encodeImage(img agenttools.Image) (map[string]any, error) {
	if len(img.Data) > maxScreenshotBytes {
		pic, _, err := images.Decode(img.Data)
		if err != nil {
			return nil, err
		}
		img.Format, img.Data = "", nil
		for _, q := range []int{85, 70, 50} {
			if b, err := images.Encode(pic, "jpeg", q); err == nil && len(b) <= maxScreenshotBytes {
				img.Format, img.Data = "jpeg", b
				break
			}
		}
		for side := max(img.Width, img.Height) / 2; img.Data == nil && side >= 256; side /= 2 {
			small, err := images.Thumb(pic, side)
			if err != nil {
				return nil, err
			}
			if b, err := images.Encode(small, "jpeg", 70); err == nil && len(b) <= maxScreenshotBytes {
				sb := small.Bounds()
				img.Format, img.Data, img.Width, img.Height = "jpeg", b, sb.Dx(), sb.Dy()
			}
		}
		if img.Data == nil {
			return nil, agenttools.ErrTooLarge
		}
	}
	return map[string]any{"format": img.Format, "width": img.Width, "height": img.Height, "data": base64.StdEncoding.EncodeToString(img.Data)}, nil
}

func parseTarget(raw string, defProfile int) (string, int, bool) {
	pkg, user, ok := deviceapi.ParseAppTarget(raw)
	if !ok {
		return "", 0, false
	}
	if !strings.Contains(raw, "@") {
		user = defProfile
	}
	return pkg, user, true
}

func optProfileArg(args []any, i int, def int) (int, error) {
	if i >= len(args) || args[i] == nil {
		return def, nil
	}
	if f, ok := args[i].(float64); ok {
		if f != float64(int(f)) || !agenttools.ValidProfile(int(f)) {
			return 0, errArgs
		}
		return int(f), nil
	}
	var opts struct {
		Profile *int `json:"profile"`
	}
	if err := into(args, i, &opts); err != nil {
		return 0, err
	}
	if opts.Profile == nil {
		return def, nil
	}
	if !agenttools.ValidProfile(*opts.Profile) {
		return 0, errArgs
	}
	return *opts.Profile, nil
}

func appDataModule(a agenttools.AppData, granted []string, defProfile int) scripthost.Module {
	a = agenttools.AppDataOr(a)
	allowed := func(raw string) (string, int, error) {
		pkg, profile, ok := parseTarget(raw, defProfile)
		if !ok || !agenttools.ValidPackage(pkg) {
			return "", 0, errArgs
		}
		if !slices.Contains(granted, "appdata:"+pkg) && !slices.Contains(granted, "*") {
			return "", 0, fmt.Errorf("%w: needs appdata:%s", scripthost.ErrCapability, pkg)
		}
		return pkg, profile, nil
	}
	return scripthost.Module{
		"query": {Call: func(ctx context.Context, args []any) (any, error) {
			rawPkg, _ := str(args, 0)
			pkg, profile, err := allowed(rawPkg)
			if err != nil {
				return nil, err
			}
			db, err := str(args, 1)
			if err != nil {
				return nil, err
			}
			q, err := str(args, 2)
			if err != nil {
				return nil, err
			}
			var params []any
			if len(args) > 3 && args[3] != nil {
				if err := into(args, 3, &params); err != nil {
					return nil, err
				}
			}
			profile, err = optProfileArg(args, 4, profile)
			if err != nil {
				return nil, err
			}
			r, err := a.Query(ctx, pkg, profile, db, q, params, 200)
			if err != nil {
				return nil, toolErr(err)
			}
			return map[string]any{"columns": r.Columns, "rows": r.Rows, "truncated": r.Truncated, "possiblyIncomplete": r.PossiblyIncomplete}, nil
		}},
		"summary": {Call: func(ctx context.Context, args []any) (any, error) {
			rawPkg, _ := str(args, 0)
			pkg, profile, err := allowed(rawPkg)
			if err != nil {
				return nil, err
			}
			profile, err = optProfileArg(args, 1, profile)
			if err != nil {
				return nil, err
			}
			out, err := a.Summary(ctx, pkg, profile)
			return out, toolErr(err)
		}},
	}
}

func deviceModule(d agenttools.Devices, wc agenttools.WebContent, pages func(ctx context.Context) error, granted []string, defProfile int) scripthost.Module {
	d = agenttools.DevicesOr(d)
	wc = agenttools.WebContentOr(wc)
	read := func(f func(ctx context.Context, args []any) (any, error)) scripthost.Func {
		return scripthost.Func{Need: "devices", Call: func(ctx context.Context, a []any) (any, error) { v, err := f(ctx, a); return v, toolErr(err) }}
	}
	act := func(f func(ctx context.Context, args []any) error) scripthost.Func {
		return scripthost.Func{Need: "devices.control", Mutates: true, Call: func(ctx context.Context, a []any) (any, error) { return nil, toolErr(f(ctx, a)) }}
	}
	return scripthost.Module{
		"status": read(func(ctx context.Context, _ []any) (any, error) { return d.Status(ctx) }),
		"screenshot": read(func(ctx context.Context, a []any) (any, error) {
			if err := pages(ctx); err != nil {
				return nil, err
			}
			display := optNum(a, 0)
			img, err := d.Screenshot(ctx, display)
			if err != nil {
				return nil, err
			}
			return encodeImage(img)
		}),
		"tree": read(func(ctx context.Context, a []any) (any, error) {
			root, err := d.UITree(ctx, optNum(a, 0))
			if err == nil && pages(ctx) != nil {
				root = withoutPages(root)
			}
			return root, err
		}),
		"apps": read(func(ctx context.Context, a []any) (any, error) {
			profile, err := optProfileArg(a, 0, defProfile)
			if err != nil {
				return nil, err
			}
			return d.Apps(ctx, profile)
		}),
		"tap": act(func(ctx context.Context, a []any) error {
			return d.Tap(ctx, optNum(a, 0), optNum(a, 1), optNum(a, 2))
		}),
		"swipe": act(func(ctx context.Context, a []any) error {
			return d.Swipe(ctx, optNum(a, 0), optNum(a, 1), optNum(a, 2), optNum(a, 3), optNum(a, 4), optNum(a, 5))
		}),
		"key": act(func(ctx context.Context, a []any) error {
			key, err := str(a, 1)
			if err != nil {
				return err
			}
			return d.Key(ctx, optNum(a, 0), key)
		}),
		"text": act(func(ctx context.Context, a []any) error {
			text, err := str(a, 1)
			if err != nil || len(text) > 4096 {
				return errArgs
			}
			return d.Text(ctx, optNum(a, 0), text)
		}),
		"act": act(func(ctx context.Context, a []any) error {
			var sel agenttools.Selector
			var ac agenttools.Action
			if err := into(a, 1, &sel); err != nil {
				return err
			}
			if err := into(a, 2, &ac); err != nil {
				return err
			}
			return d.Act(ctx, optNum(a, 0), sel, ac)
		}),
		"launch": act(func(ctx context.Context, a []any) error {
			rawPkg, err := str(a, 1)
			if err != nil {
				return err
			}
			pkg, profile, ok := parseTarget(rawPkg, defProfile)
			if !ok || !agenttools.ValidPackage(pkg) {
				return errArgs
			}
			profile, err = optProfileArg(a, 2, profile)
			if err != nil {
				return err
			}
			if !appGranted(granted, pkg) {
				return fmt.Errorf("%w: needs apps:%s", scripthost.ErrCapability, pkg)
			}
			return d.LaunchApp(ctx, optNum(a, 0), pkg, profile)
		}),
		"stop": act(func(ctx context.Context, a []any) error {
			rawPkg, err := str(a, 0)
			if err != nil {
				return err
			}
			pkg, profile, ok := parseTarget(rawPkg, defProfile)
			if !ok || !agenttools.ValidPackage(pkg) {
				return errArgs
			}
			profile, err = optProfileArg(a, 1, profile)
			if err != nil {
				return err
			}
			if !appGranted(granted, pkg) {
				return fmt.Errorf("%w: needs apps:%s", scripthost.ErrCapability, pkg)
			}
			return d.StopApp(ctx, pkg, profile)
		}),
		"shell": {Need: "devices.shell", Call: func(ctx context.Context, a []any) (any, error) {
			cmd, err := str(a, 0)
			if err != nil {
				return nil, err
			}
			var args map[string]string
			if len(a) > 1 && a[1] != nil {
				if err := into(a, 1, &args); err != nil {
					return nil, err
				}
			}
			res, err := terminal.Run(ctx, d, cmd, args, false)
			return res, toolErr(err)
		}},
		"page": {Need: "web", Call: func(ctx context.Context, a []any) (any, error) {
			if err := pages(ctx); err != nil {
				return nil, toolErr(err)
			}
			p, err := wc.Page(ctx, optNum(a, 0), agenttools.PageOptions{Format: optStr(a, 1), MaxBytes: 1 << 20})
			return p, toolErr(err)
		}},
	}
}

type httpDoer interface {
	Do(ctx context.Context, req fetch.Request) (fetch.Response, error)
}

// fixedFetch is Deps.Fetch behind the policy's check of scheme and hosts.
type fixedFetch struct {
	policy func(ctx context.Context) fetch.Policy
	do     func(ctx context.Context, req fetch.Request) (fetch.Response, error)
}

func (f fixedFetch) Do(ctx context.Context, req fetch.Request) (fetch.Response, error) {
	u, err := url.Parse(req.URL)
	if err != nil || u.Scheme != "https" {
		return fetch.Response{}, fmt.Errorf("%w: only https URLs are fetched", agenttools.ErrDenied)
	}
	p := f.policy(ctx)
	if why := fetch.Blocked(p, u.Hostname()); why != "" {
		return fetch.Response{}, fmt.Errorf("%w: %s", fetch.ErrBlocked, why)
	}
	if why := fetch.Denial(p, u.Hostname()); why != "" {
		return fetch.Response{}, fmt.Errorf("%w: %s", agenttools.ErrDenied, why)
	}
	return f.do(ctx, req)
}

const viaBrowser = "browser"

// browserDoer sends the requests of a run through the phone's browser, under the policy of its other requests.
type browserDoer struct {
	policy  func(ctx context.Context) fetch.Policy
	browser fetch.Browser
	// may is what the caller and the function need beyond "net".
	may func(ctx context.Context) error
}

func (b *browserDoer) Do(ctx context.Context, req fetch.Request) (fetch.Response, error) {
	if b == nil {
		return fetch.Response{}, fmt.Errorf("%w: http.fetch via \"browser\" is not available here", agenttools.ErrDenied)
	}
	if err := b.may(ctx); err != nil {
		return fetch.Response{}, err
	}
	return fetch.ViaBrowser(ctx, b.policy(ctx), b.browser, req)
}

func (s *Service) browserClient(granted, hosts []string) *browserDoer {
	b, ok := s.deps.WebContent.(fetch.Browser)
	if !ok {
		return nil
	}
	return &browserDoer{policy: s.httpPolicy(hosts), browser: b, may: func(ctx context.Context) error {
		if !scripthost.Granted(granted, "web") {
			return fmt.Errorf("%w: http.fetch via \"browser\" needs web", scripthost.ErrCapability)
		}
		if err := s.pageText(ctx); err != nil {
			return err
		}
		c := runFrom(ctx).caller
		if !c.mayBrowse() {
			return fmt.Errorf("%w: http.fetch via \"browser\" is for callers with devices.control", scripthost.ErrCapability)
		}
		return s.may(ctx, c.owner(), "devices.control")
	}}
}

type fetchOpts struct {
	fetch.Request
	Via  string          `json:"via"`
	Key  json.RawMessage `json:"key"`
	File json.RawMessage `json:"file"`
}

func (o fetchOpts) filed() bool { return len(o.File) > 0 && string(o.File) != "null" }

func (o fetchOpts) keyed() bool { return len(o.Key) > 0 && string(o.Key) != "null" }

func fetchArgs(a []any) (fetchOpts, error) {
	var opts fetchOpts
	url, err := str(a, 0)
	if err != nil {
		return opts, err
	}
	if len(a) > 1 && a[1] != nil {
		if err := into(a, 1, &opts); err != nil {
			return opts, err
		}
	}
	opts.URL = url
	return opts, nil
}

// changesSite: the browser sends the owner's sign-in along, so there anything but a read is a change.
func changesSite(a []any) bool {
	o, err := fetchArgs(a)
	return err == nil && o.Via == viaBrowser && fetch.Changes(o.Method)
}

// writesSite says whether a request may change something, whoever sends it. Many sites also read with POST, so it counts
// only in a function that says it pays, sends or deletes.
func writesSite(a []any) bool {
	o, err := fetchArgs(a)
	return err == nil && fetch.Changes(o.Method)
}

func httpModule(c httpDoer, browser *browserDoer, put putKey, attach attachFile) scripthost.Module {
	var count atomic.Int32
	return scripthost.Module{
		"fetch": {Need: "net", Changes: changesSite, Call: func(ctx context.Context, a []any) (any, error) {
			if count.Add(1) > MaxRequestsPerRun {
				return nil, fmt.Errorf("%w: requests per run", scripthost.ErrTooLarge)
			}
			opts, err := fetchArgs(a)
			if err != nil {
				return nil, err
			}
			switch {
			case opts.Via == viaBrowser && opts.keyed():
				return nil, fmt.Errorf("%w: a key goes out with a request of the server; leave out via \"browser\"", agenttools.ErrInvalid)
			case opts.Via == viaBrowser && opts.filed():
				return nil, fmt.Errorf("%w: a file goes out with a request of the server; leave out via \"browser\"", agenttools.ErrInvalid)
			case opts.Via == viaBrowser:
				res, err := browser.Do(ctx, opts.Request)
				return res, toolErr(err)
			case opts.Via != "" && opts.Via != "server":
				return nil, fmt.Errorf("%w: via is \"server\" or \"browser\"", agenttools.ErrInvalid)
			case opts.Session.Name != "":
				return nil, toolErr(fetch.ErrSession)
			}
			if opts.filed() {
				if attach == nil {
					return nil, askErr("files of the phone are not available here")
				}
				done, err := attach(ctx, opts.File, &opts.Request)
				if err != nil {
					return nil, toolErr(err)
				}
				defer done()
			}
			if opts.keyed() {
				return withKey(ctx, c, put, opts.Key, opts.Request)
			}
			res, err := c.Do(ctx, opts.Request)
			if err == nil && browser != nil && browser.may(ctx) == nil {
				res.Hint = fetch.Hint(ctx, browser.browser, res.Status)
			}
			return res, toolErr(err)
		}},
	}
}

func decodeB64Image(args []any, i int) (agenttools.Image, error) {
	s, err := str(args, i)
	if err != nil {
		return agenttools.Image{}, err
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return agenttools.Image{}, errArgs
	}
	return agenttools.Image{Data: b}, nil
}

func imageModule() scripthost.Module {
	op := func(f func(a []any) (any, error)) scripthost.Func {
		return scripthost.Func{Need: "image", Call: func(_ context.Context, a []any) (any, error) { v, err := f(a); return v, toolErr(err) }}
	}
	load := func(a []any) (agenttools.Image, error) {
		raw, err := decodeB64Image(a, 0)
		if err != nil {
			return agenttools.Image{}, err
		}
		return raw, nil
	}
	return scripthost.Module{
		"info": op(func(a []any) (any, error) {
			raw, err := load(a)
			if err != nil {
				return nil, err
			}
			_, info, err := images.Decode(raw.Data)
			return info, err
		}),
		"crop": op(func(a []any) (any, error) {
			raw, err := load(a)
			if err != nil {
				return nil, err
			}
			img, _, err := images.Decode(raw.Data)
			if err != nil {
				return nil, err
			}
			c, err := images.Crop(img, optNum(a, 1), optNum(a, 2), optNum(a, 3), optNum(a, 4))
			if err != nil {
				return nil, err
			}
			b, err := images.Encode(c, "png", 0)
			return base64.StdEncoding.EncodeToString(b), err
		}),
		"resize": op(func(a []any) (any, error) {
			raw, err := load(a)
			if err != nil {
				return nil, err
			}
			img, _, err := images.Decode(raw.Data)
			if err != nil {
				return nil, err
			}
			r, err := images.Resize(img, optNum(a, 1), optNum(a, 2))
			if err != nil {
				return nil, err
			}
			b, err := images.Encode(r, "png", 0)
			return base64.StdEncoding.EncodeToString(b), err
		}),
		"codes": op(scanCodes),
		"compare": op(func(a []any) (any, error) {
			x, err := decodeB64Image(a, 0)
			if err != nil {
				return nil, err
			}
			y, err := decodeB64Image(a, 1)
			if err != nil {
				return nil, err
			}
			ix, _, err := images.Decode(x.Data)
			if err != nil {
				return nil, err
			}
			iy, _, err := images.Decode(y.Data)
			if err != nil {
				return nil, err
			}
			return images.Compare(ix, iy, optNum(a, 2))
		}),
	}
}

func dataModules(st *agentdata.Store, owner agentdata.Owner, granted []string) map[string]scripthost.Module {
	data, _ := dbModule(st, owner, granted)
	return map[string]scripthost.Module{
		"kv": {
			"get": {Need: "kv", Call: func(ctx context.Context, a []any) (any, error) {
				k, err := str(a, 0)
				if err != nil {
					return nil, err
				}
				e, err := st.KVGet(ctx, owner, k)
				if errors.Is(err, agentdata.ErrNotFound) {
					return nil, nil
				}
				if err != nil {
					return nil, toolErr(err)
				}
				return e.Value, nil
			}},
			"set": {Need: "kv", Call: func(ctx context.Context, a []any) (any, error) {
				k, err := str(a, 0)
				if err != nil || len(a) < 2 {
					return nil, errArgs
				}
				v, _ := json.Marshal(a[1])
				return nil, toolErr(st.KVSet(ctx, owner, k, v, owner.String()))
			}},
			"delete": {Need: "kv", Call: func(ctx context.Context, a []any) (any, error) {
				k, err := str(a, 0)
				if err != nil {
					return nil, err
				}
				return nil, toolErr(st.KVDelete(ctx, owner, k))
			}},
			"list": {Need: "kv", Call: func(ctx context.Context, a []any) (any, error) {
				es, err := st.KVList(ctx, owner, optStr(a, 0), 1000)
				return es, toolErr(err)
			}},
		},
		"db": data,
	}
}

func optFace(a []any, i int) (*widgetdef.Face, error) {
	if len(a) <= i || a[i] == nil {
		return nil, nil
	}
	var face widgetdef.Face
	if err := intoWidget(a, i, &face); err != nil {
		return nil, err
	}
	return &face, nil
}

func widgetModule(svc *widgets.Service, owner string) scripthost.Module {
	if svc == nil {
		return nil
	}
	return scripthost.Module{
		"define": {Need: "widgets", Call: func(ctx context.Context, a []any) (any, error) {
			id, err := str(a, 0)
			if err != nil {
				return nil, err
			}
			var def widgets.Definition
			if err := intoWidget(a, 1, &def); err != nil {
				return nil, err
			}
			w, err := svc.Define(ctx, owner, id, def)
			return w, toolErr(err)
		}},
		"update": {Need: "widgets", Call: func(ctx context.Context, a []any) (any, error) {
			id, err := str(a, 0)
			if err != nil {
				return nil, err
			}
			var blocks widgetdef.Blocks
			if err := intoWidget(a, 1, &blocks); err != nil {
				return nil, err
			}
			face, err := optFace(a, 2)
			if err != nil {
				return nil, err
			}
			w, err := svc.Update(ctx, owner, id, face, blocks)
			return w, toolErr(err)
		}},
		"remove": {Need: "widgets", Call: func(ctx context.Context, a []any) (any, error) {
			id, err := str(a, 0)
			if err != nil {
				return nil, err
			}
			return nil, toolErr(svc.Remove(ctx, owner, id))
		}},
		"list": {Need: "widgets", Call: func(ctx context.Context, _ []any) (any, error) {
			ws, err := svc.List(ctx, owner)
			return ws, toolErr(err)
		}},
	}
}

func notifyModule(f func(ctx context.Context, owner, title, body string) error, owner string) scripthost.Module {
	return scripthost.Module{
		"send": {Need: "notify", Call: func(ctx context.Context, a []any) (any, error) {
			title, err := str(a, 0)
			if err != nil || len(title) > 200 {
				return nil, errArgs
			}
			body := optStr(a, 1)
			if len(body) > 4000 {
				return nil, errArgs
			}
			if f == nil {
				return nil, toolErr(agenttools.ErrUnavailable)
			}
			return nil, toolErr(f(ctx, owner, title, body))
		}},
	}
}

func (s *Service) httpPolicy(hosts []string) func(ctx context.Context) fetch.Policy {
	return func(ctx context.Context) fetch.Policy {
		p := fetch.Policy{HTTPSOnly: true}
		if s.deps.HTTPPolicy != nil {
			p = s.deps.HTTPPolicy(ctx)
		}
		p.Allow, p.Lists = hosts, "the skill's hosts"
		return p
	}
}

func (s *Service) httpClient(hosts []string) httpDoer {
	policy := s.httpPolicy(hosts)
	if s.deps.Fetch != nil {
		return fixedFetch{policy: policy, do: s.deps.Fetch}
	}
	return fetch.New(policy)
}

func (s *Service) modules(slug string, granted, hosts []string, defProfile int) map[string]scripthost.Module {
	owner := "skill:" + slug
	m := map[string]scripthost.Module{
		"devices":  deviceModule(s.deps.Devices, s.deps.WebContent, s.pageText, granted, defProfile),
		"appdata":  appDataModule(s.deps.AppData, granted, defProfile),
		"http":     httpModule(s.httpClient(hosts), nil, nil, s.attach(granted, defProfile)),
		"settings": s.settingsModule(slug),
		"image":    imageModule(),
		"notify":   notifyModule(s.deps.Notify, owner),
	}
	if s.deps.Data != nil {
		maps.Copy(m, dataModules(s.deps.Data, agentdata.Owner{Kind: "skill", ID: slug}, granted))
	}
	maps.Copy(m, s.commModules(slug))
	m["codes"] = codesModule(s.deps.Codes, slug, granted)
	if w := widgetModule(s.deps.Widgets, owner); w != nil {
		m["widgets"] = w
	}
	m["assets"] = assetsModule(s.deps.Assets, owner, imageFetcher(granted, s.httpClient(hosts)))
	m["wallet"] = walletModule(s.deps.Wallet, slug)
	m["calendar"] = calendarModule(s.deps.Calendar, owner)
	m["ai"] = aiModule(s.deps.AI, s.deps.Assets, slug, owner)
	maps.Copy(m, declareModules())
	m["hooks"] = s.hooksModule(slug, nil, time.Time{})
	m["task"] = s.snapshotModule(slug, "", Hooks{DryRun: true})
	m["agent"] = agentModule(func(string) error { return ErrWaiting })
	m["storage"] = s.livingStorage(storageModule(s.deps.Storage, slug, s.deps.Hide), slug)
	m["files"] = filesModule(s.deps.Files, granted, s.keepFile(slug), defProfile)
	m["mcp"] = (&mcpRun{mcp: s.mcpServers(), granted: granted, hide: s.deps.Hide}).module()
	if t := trafficModule(trafficSource{ring: s.deps.Traffic, work: runWork, mark: s.trafficMark, replay: s.deps.Replay, granted: granted, policy: s.httpPolicy(hosts), unread: s.deps.BrowserUnread}); t != nil {
		m["traffic"] = t
	}
	return m
}

func (s *Service) trafficMark() uint64 { return s.deps.Traffic.Seq() }

func (s *Service) switcher() agenttools.Switcher {
	sw, _ := s.deps.Devices.(agenttools.Switcher)
	return sw
}

func (s *Service) stubModules() map[string]scripthost.Module {
	m := s.modules("describe", nil, nil, 0)
	maps.Copy(m["devices"], switchModule(nil, appScope{}))
	m["signin"] = signInModule(nil, SignInCaller{}, signInScope{}, 0)
	m["ask"] = testAskModule(nil)
	m["artifacts"] = s.runArtifacts("describe", nil, Hooks{}, &life{ended: true})
	return m
}

type fixtureHTTP struct {
	responses map[string]fetch.Response
	has       string
}

func (f fixtureHTTP) Do(_ context.Context, req fetch.Request) (fetch.Response, error) {
	method := req.Method
	if method == "" {
		method = "GET"
	}
	r, ok := f.responses[method+" "+req.URL]
	if !ok {
		return fetch.Response{}, fmt.Errorf("%w: no recorded answer for %q; %s", agenttools.ErrNotFound, method+" "+sketch.MaskURL(req.URL), f.has)
	}
	if r.Headers == nil {
		r.Headers = map[string]string{}
	}
	if r.Encoding == "" {
		r.Encoding = "text"
	}
	r.URL = req.URL
	return r, nil
}

// browser answers from the same fixtures after the checks of a real request, so a test fails where the run would.
func (f fixtureHTTP) browser() *browserDoer {
	return &browserDoer{
		policy:  func(context.Context) fetch.Policy { return fetch.Policy{Allow: []string{"*"}} },
		browser: fixtureBrowser{f}, may: func(context.Context) error { return nil },
	}
}

type fixtureBrowser struct{ fixtureHTTP }

func (f fixtureBrowser) Fetch(ctx context.Context, req fetch.BrowserRequest) (fetch.Response, error) {
	return f.Do(ctx, fetch.Request{Method: req.Method, URL: req.URL})
}

func testDeviceModule(devs *fake.Devices) scripthost.Module {
	m := deviceModule(devs, fake.WebContent{}, func(context.Context) error { return nil }, []string{"*"}, 0)
	maps.Copy(m, switchModule(devs, appScope{any: true}))
	return m
}

func testHTTPModule(files scripthost.Files, phone agenttools.Files) scripthost.Module {
	const file = "fixtures/http.json"
	fx := fixtureHTTP{responses: map[string]fetch.Response{}, has: file + ` is not there; it is { "GET https://...": { "status": 200, "body": "..." } }`}
	if raw, ok := files[file]; ok {
		if fx.has = file + " has none"; json.Unmarshal([]byte(raw), &fx.responses) != nil {
			fx.has = file + ` is not { "GET https://...": { "status": 200, "body": "..." } }`
		} else if len(fx.responses) > 0 {
			var has []string
			for _, k := range slices.Sorted(maps.Keys(fx.responses)) {
				method, at, _ := strings.Cut(k, " ")
				has = append(has, method+" "+sketch.MaskURL(at))
			}
			fx.has = file + " has: " + firstOf(has, maxNamedFlows)
		}
	}
	return httpModule(fx, fx.browser(), testKeys, attachFrom(phone, []string{"*"}, 0, func(context.Context) error { return nil }))
}

func testModules(files scripthost.Files) map[string]scripthost.Module {
	return testModulesOn(files, testDevices(files, nil), "")
}

// testModulesOn are the modules of a test on one phone, whose recorded traffic is that of app.
func testModulesOn(files scripthost.Files, devs *fake.Devices, app string) map[string]scripthost.Module {
	var mu sync.Mutex
	kv := map[string]json.RawMessage{}
	ws := map[string]any{}
	return map[string]scripthost.Module{
		"devices":  testDeviceModule(devs),
		"appdata":  appDataModule(nil, []string{"*"}, 0),
		"traffic":  testTrafficModule(files, app),
		"settings": fixedSettings(json.RawMessage(files[SettingsFile])),
		"http":     testHTTPModule(files, testFiles(files)),
		"files":    filesModule(testFiles(files), []string{"*"}, nil, 0),
		"image":    imageModule(),
		"assets":   testAssetsModule(),
		"wallet":   testWalletModule(),
		"ai":       testAIModule(files),
		"calendar": testCalendarModule(files),
		"notify":   {"send": {Call: func(context.Context, []any) (any, error) { return nil, nil }}},
		"mcp":      testMCPModule(files),
		"kv": {
			"get": {Call: func(_ context.Context, a []any) (any, error) {
				k, _ := str(a, 0)
				mu.Lock()
				defer mu.Unlock()
				if v, ok := kv[k]; ok {
					return v, nil
				}
				return nil, nil
			}},
			"set": {Call: func(_ context.Context, a []any) (any, error) {
				k, err := str(a, 0)
				if err != nil || len(a) < 2 {
					return nil, errArgs
				}
				v, _ := json.Marshal(a[1])
				mu.Lock()
				defer mu.Unlock()
				if len(kv) >= 1000 {
					return nil, askErr("a test keeps at most 1000 keys")
				}
				kv[k] = v
				return nil, nil
			}},
			"delete": {Call: func(_ context.Context, a []any) (any, error) {
				k, _ := str(a, 0)
				mu.Lock()
				delete(kv, k)
				mu.Unlock()
				return nil, nil
			}},
		},
		"widgets": {
			"define": {Call: func(_ context.Context, a []any) (any, error) {
				id, err := str(a, 0)
				if err != nil {
					return nil, err
				}
				var def widgets.Definition
				if err := intoWidget(a, 1, &def); err != nil {
					return nil, err
				}
				if err := def.Validate(); err != nil {
					return nil, toolErr(err)
				}
				mu.Lock()
				ws[id] = def
				mu.Unlock()
				return map[string]any{"id": id}, nil
			}},
			"update": {Call: func(_ context.Context, a []any) (any, error) {
				var blocks widgetdef.Blocks
				if err := intoWidget(a, 1, &blocks); err != nil {
					return nil, err
				}
				face, err := optFace(a, 2)
				if err != nil {
					return nil, err
				}
				return nil, toolErr(widgets.ValidateBlocks(face, blocks))
			}},
		},
	}
}
