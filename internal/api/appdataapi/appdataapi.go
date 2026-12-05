package appdataapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/devicesapi"
	"github.com/popcan-app/popcan/internal/api/filesapi"
	"github.com/popcan-app/popcan/internal/appdata"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/sqlview"
)

const (
	scopeRead   = "devices.read"
	scopeWrite  = "devices.write"
	tag         = "Apps data"
	socketName  = "appdata"
	feature     = "appdata"
	basePath    = "/api/v1/apps-data/{id}/{package}"
	maxPackages = 200
	maxCache    = 4096
)

type Fleet interface {
	List(ctx context.Context) ([]fleet.Device, error)
	Do(ctx context.Context, id string, f func(*deviceapi.Client) error) error
	Socket(ctx context.Context, id, name string) (net.Conn, error)
}

type Options struct {
	Now         func() time.Time
	Log         *slog.Logger
	ListWait    time.Duration
	CopyWait    time.Duration
	CacheFor    time.Duration
	MaxCopies   int
	Parallel    int
	MaxPackages int
}

type Handler struct {
	f      Fleet
	st     *appdata.Store
	o      Options
	copies chan struct{}
	mu     sync.Mutex
	cache  map[string]cached
}

type cached struct {
	at  time.Time
	dbs []deviceapi.AppDatabase
}

type Database struct {
	Path        string `json:"path"`
	Size        int64  `json:"size"`
	WAL         bool   `json:"wal"`
	Copied      bool   `json:"copied"`
	UserVersion int64  `json:"userVersion"`
}

type App struct {
	Package   string     `json:"package"`
	Label     string     `json:"label,omitempty"`
	CopiedAt  int64      `json:"copiedAt,omitempty" doc:"Unix seconds of the last copy; 0 when there is none"`
	Skipped   int        `json:"skipped,omitempty"`
	Databases []Database `json:"databases"`
}

type DeviceData struct {
	ID     string       `json:"id"`
	Name   string       `json:"name"`
	Kind   devices.Kind `json:"kind" enum:"phone,tablet"`
	Online bool         `json:"online"`
	Source string       `json:"source" enum:"live,copy"`
	Error  string       `json:"error,omitempty" doc:"Why the live list is missing: a device error code, unsupported or unavailable"`
	Apps   []App        `json:"apps"`
}

type AppPath struct {
	devicesapi.PackagePath
}

type DBQuery struct {
	devicesapi.PackagePath
	DB string `query:"db" required:"true" maxLength:"1024" doc:"A database path from the list, such as data/databases/notes.db"`
}

type QueryBody struct {
	SQL string `json:"sql" minLength:"1" maxLength:"100000"`
}

func Register(s *api.Server, f Fleet, st *appdata.Store, o Options) *Handler {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.ListWait <= 0 {
		o.ListWait = 20 * time.Second
	}
	if o.CopyWait <= 0 {
		o.CopyWait = 10 * time.Minute
	}
	if o.CacheFor <= 0 {
		o.CacheFor = 30 * time.Second
	}
	if o.MaxCopies <= 0 {
		o.MaxCopies = 2
	}
	if o.Parallel <= 0 {
		o.Parallel = 4
	}
	if o.MaxPackages <= 0 {
		o.MaxPackages = maxPackages
	}
	s.PrefixSchemas(reflect.TypeFor[Handler]().PkgPath(), "AppsData")
	h := &Handler{f: f, st: st, o: o, copies: make(chan struct{}, o.MaxCopies), cache: map[string]cached{}}
	h.register(s)
	return h
}

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}}, scope)
}

func Err(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, appdata.ErrInvalid), errors.Is(err, sqlview.ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid request")
	case errors.Is(err, appdata.ErrNotFound):
		return huma.Error404NotFound("no copy of this database")
	case errors.Is(err, sqlview.ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, sqlview.ErrDenied):
		return huma.Error403Forbidden("only reading statements are allowed here")
	case errors.Is(err, sqlview.ErrTooLarge), errors.Is(err, appdata.ErrTooLarge):
		return huma.Error422UnprocessableEntity("a limit was hit")
	case errors.Is(err, sqlview.ErrFailed):
		return huma.Error422UnprocessableEntity("the statement failed")
	case errors.Is(err, appdata.ErrIncomplete):
		return huma.Error502BadGateway("the device sent an incomplete copy")
	case errors.Is(err, appdata.ErrBusy):
		return huma.Error503ServiceUnavailable("busy, try again")
	case errors.Is(err, appdata.ErrFailed):
		return huma.Error500InternalServerError("copy failed")
	}
	return devicesapi.Err(err)
}

func (h *Handler) register(s *api.Server) {
	api.Register(s, op("appsdata-list", http.MethodGet, "/api/v1/apps-data", "Devices with the SQLite databases of their apps: live for running devices, the last copy otherwise", scopeRead),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []DeviceData }, error) {
			out, err := h.list(ctx)
			return &struct{ Body []DeviceData }{Body: out}, Err(err)
		})
	api.Register(s, op("appsdata-copy", http.MethodPost, basePath+"/copy", "Copy an app's databases from a running device; the app is force-stopped while it is copied", scopeWrite),
		func(ctx context.Context, in *AppPath) (*struct{ Body App }, error) {
			a, err := h.copy(ctx, in.ID, in.Package)
			return &struct{ Body App }{Body: a}, Err(err)
		})
	api.Register(s, op("appsdata-tables", http.MethodGet, basePath+"/tables", "Tables of one copied database with columns, indexes and row counts", scopeRead),
		func(ctx context.Context, in *DBQuery) (*struct{ Body []sqlview.Table }, error) {
			t, err := h.st.Tables(ctx, in.ID, in.Package, in.DB)
			return &struct{ Body []sqlview.Table }{Body: t}, Err(err)
		})
	api.Register(s, op("appsdata-rows", http.MethodGet, basePath+"/rows", "A page of rows of one table of a copied database", scopeRead),
		func(ctx context.Context, in *struct {
			DBQuery
			Table  string `query:"table" required:"true" maxLength:"1024"`
			Limit  int    `query:"limit" minimum:"0" maximum:"1000"`
			Offset int    `query:"offset" minimum:"0" maximum:"100000000"`
		},
		) (*struct{ Body sqlview.Result }, error) {
			if in.Limit == 0 {
				in.Limit = 100
			}
			r, err := h.st.Rows(ctx, in.ID, in.Package, in.DB, in.Table, in.Limit, in.Offset)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body sqlview.Result }{Body: r}, nil
		})
	api.Register(s, op("appsdata-query", http.MethodPost, basePath+"/query", "Run a read-only SQL statement on a copied database", scopeRead),
		func(ctx context.Context, in *struct {
			DBQuery
			Body QueryBody
		},
		) (*struct{ Body sqlview.Result }, error) {
			r, err := h.st.Query(ctx, in.ID, in.Package, in.DB, in.Body.SQL)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body sqlview.Result }{Body: r}, nil
		})
	dl := op("appsdata-download", http.MethodGet, basePath+"/download", "Download the copy of one database file", scopeRead)
	dl.Responses = map[string]*huma.Response{"200": {Description: "SQLite file, always application/octet-stream", Content: map[string]*huma.MediaType{"application/octet-stream": {}}}}
	api.Register(s, dl, func(_ context.Context, in *DBQuery) (*huma.StreamResponse, error) {
		f, d, err := h.st.Open(in.ID, in.Package, in.DB)
		if err != nil {
			return nil, Err(err)
		}
		_, name, _ := strings.CutLast(d.Path, "/")
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			defer f.Close()
			hc.SetHeader("Content-Type", "application/octet-stream")
			hc.SetHeader("Content-Length", strconv.FormatInt(d.Size, 10))
			hc.SetHeader("Content-Disposition", filesapi.Attachment(name))
			hc.SetHeader("X-Content-Type-Options", "nosniff")
			hc.SetHeader("Content-Security-Policy", "sandbox; default-src 'none'")
			hc.SetHeader("Cache-Control", "no-store")
			hc.SetStatus(http.StatusOK)
			_, _ = io.Copy(hc.BodyWriter(), io.LimitReader(f, d.Size))
		}}, nil
	})
}

func (h *Handler) copy(ctx context.Context, id, pkg string) (App, error) {
	if !appdata.ValidDevice(id) || !deviceapi.ValidPackage(pkg) {
		return App{}, appdata.ErrInvalid
	}
	select {
	case h.copies <- struct{}{}:
	default:
		return App{}, appdata.ErrBusy
	}
	defer func() { <-h.copies }()
	ctx, cancel := context.WithTimeout(ctx, h.o.CopyWait)
	defer cancel()
	supported := false
	if err := h.f.Do(ctx, id, func(c *deviceapi.Client) error {
		supported = c.Hello().Has(feature)
		return nil
	}); err != nil {
		return App{}, err
	}
	if !supported {
		return App{}, &deviceapi.Error{Code: "unsupported"}
	}
	conn, err := h.f.Socket(ctx, id, socketName)
	if err != nil {
		return App{}, err
	}
	defer conn.Close()
	r, err := deviceapi.ExportAppData(ctx, conn, deviceapi.AppDataExport{Package: pkg, Parts: []string{"data", "user_de"}})
	if err != nil {
		return App{}, err
	}
	m, err := h.st.Refresh(ctx, id, pkg, r)
	if err != nil {
		return App{}, err
	}
	h.mu.Lock()
	delete(h.cache, id+"/"+pkg)
	h.mu.Unlock()
	return fromCopy(m, ""), nil
}

func fromCopy(m appdata.Manifest, label string) App {
	a := App{Package: m.Package, Label: label, CopiedAt: m.CopiedAt, Skipped: m.Skipped, Databases: []Database{}}
	for _, d := range m.Databases {
		a.Databases = append(a.Databases, Database{Path: d.Path, Size: d.Size, WAL: d.WAL, Copied: true, UserVersion: d.UserVersion})
	}
	return a
}

func (h *Handler) list(ctx context.Context) ([]DeviceData, error) {
	devs, err := h.f.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]DeviceData, len(devs))
	var wg sync.WaitGroup
	for i, d := range devs {
		out[i] = DeviceData{ID: d.ID, Name: d.Name, Kind: d.Kind, Online: d.State == devices.Running, Source: "copy", Apps: []App{}}
		wg.Go(func() { h.device(ctx, &out[i]) })
	}
	wg.Wait()
	return out, nil
}

func (h *Handler) device(ctx context.Context, d *DeviceData) {
	defer func() {
		if recover() != nil {
			d.Error = "unavailable"
		}
	}()
	copies, _ := h.st.Copies(d.ID)
	byPkg := map[string]appdata.Manifest{}
	for _, m := range copies {
		byPkg[m.Package] = m
	}
	if d.Online {
		live, labels, err := h.live(ctx, d.ID)
		if err == nil {
			d.Source = "live"
			pkgs := slices.Collect(maps.Keys(live))
			for p := range byPkg {
				if _, ok := live[p]; !ok {
					pkgs = append(pkgs, p)
				}
			}
			slices.Sort(pkgs)
			for _, pkg := range pkgs {
				if a, ok := merge(pkg, labels[pkg], live[pkg], byPkg[pkg]); ok {
					d.Apps = append(d.Apps, a)
				}
			}
			return
		}
		d.Error = errCode(err)
	}
	for _, m := range copies {
		if len(m.Databases) > 0 {
			d.Apps = append(d.Apps, fromCopy(m, ""))
		}
	}
}

func merge(pkg, label string, live []deviceapi.AppDatabase, m appdata.Manifest) (App, bool) {
	a := App{Package: pkg, Label: label, CopiedAt: m.CopiedAt, Skipped: m.Skipped, Databases: []Database{}}
	copied := map[string]appdata.Database{}
	for _, c := range m.Databases {
		copied[c.Path] = c
	}
	seen := map[string]bool{}
	for _, l := range live {
		c, ok := copied[l.Path]
		seen[l.Path] = true
		a.Databases = append(a.Databases, Database{Path: l.Path, Size: l.Size, WAL: l.WAL, Copied: ok, UserVersion: c.UserVersion})
	}
	for _, c := range m.Databases {
		if !seen[c.Path] {
			a.Databases = append(a.Databases, Database{Path: c.Path, Size: c.Size, WAL: c.WAL, Copied: true, UserVersion: c.UserVersion})
		}
	}
	slices.SortFunc(a.Databases, func(x, y Database) int { return strings.Compare(x.Path, y.Path) })
	return a, len(a.Databases) > 0
}

func errCode(err error) string {
	if c := deviceapi.Code(err); c != "" {
		return c
	}
	return "unavailable"
}

func (h *Handler) live(ctx context.Context, id string) (map[string][]deviceapi.AppDatabase, map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, h.o.ListWait)
	defer cancel()
	var pkgs []deviceapi.Package
	var apps []deviceapi.App
	supported := false
	err := h.f.Do(ctx, id, func(c *deviceapi.Client) error {
		if supported = c.Hello().Has(feature); !supported {
			return nil
		}
		var err error
		if pkgs, err = c.Packages(ctx, true); err != nil {
			return err
		}
		apps, _ = c.Apps(ctx, true)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if !supported {
		return nil, nil, &deviceapi.Error{Code: "unsupported"}
	}
	labels := map[string]string{}
	for _, a := range apps {
		if a.Label != "" && labels[a.Package] == "" {
			labels[a.Package] = a.Label
		}
	}
	if len(pkgs) > h.o.MaxPackages {
		pkgs = pkgs[:h.o.MaxPackages]
	}
	out := map[string][]deviceapi.AppDatabase{}
	var mu sync.Mutex
	sem := make(chan struct{}, h.o.Parallel)
	var wg sync.WaitGroup
	for _, p := range pkgs {
		if !deviceapi.ValidPackage(p.Package) {
			continue
		}
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			dbs, ok := h.databases(ctx, id, p.Package)
			if ok && len(dbs) > 0 {
				mu.Lock()
				out[p.Package] = dbs
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return out, labels, nil
}

func (h *Handler) databases(ctx context.Context, id, pkg string) ([]deviceapi.AppDatabase, bool) {
	key := id + "/" + pkg
	now := h.o.Now()
	h.mu.Lock()
	c, ok := h.cache[key]
	h.mu.Unlock()
	if ok && now.Sub(c.at) < h.o.CacheFor {
		return c.dbs, true
	}
	var dbs []deviceapi.AppDatabase
	err := h.f.Do(ctx, id, func(c *deviceapi.Client) error {
		var err error
		dbs, err = c.AppDatabases(ctx, pkg)
		return err
	})
	if err != nil {
		return nil, false
	}
	h.mu.Lock()
	if len(h.cache) >= maxCache {
		clear(h.cache)
	}
	h.cache[key] = cached{at: now, dbs: dbs}
	h.mu.Unlock()
	return dbs, true
}
