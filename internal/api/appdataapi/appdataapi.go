package appdataapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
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
	"github.com/popcan-app/popcan/internal/applive"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/sqlview"
)

const (
	scopeRead   = "devices.read"
	tag         = "Apps data"
	socketName  = "appdata"
	feature     = "appdata"
	basePath    = "/api/v1/apps-data/{package}"
	maxPackages = 200
	maxCache    = 4096
)

type Fleet interface {
	Phone(ctx context.Context) (fleet.Device, error)
	Do(ctx context.Context, f func(*deviceapi.Client) error) error
	Socket(ctx context.Context, name string) (net.Conn, error)
}

type Options struct {
	Now         func() time.Time
	Log         *slog.Logger
	ListWait    time.Duration
	QueryWait   time.Duration
	CacheFor    time.Duration
	Parallel    int
	MaxPackages int
	// May refuses who asks an app the owner keeps from them.
	May func(ctx context.Context, pkg string) error
}

type Handler struct {
	f     Fleet
	o     Options
	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	at  time.Time
	dbs []deviceapi.AppDatabase
}

type Database struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
	WAL   bool   `json:"wal"`
}

type App struct {
	Package   string     `json:"package"`
	Label     string     `json:"label,omitempty"`
	User      int        `json:"user,omitempty"`
	Databases []Database `json:"databases"`
}

type PhoneData struct {
	Online   bool                       `json:"online"`
	Error    string                     `json:"error,omitempty" doc:"Why the live list is missing: a device error code, unsupported or unavailable"`
	User     int                        `json:"user,omitempty"`
	Profiles []deviceapi.AndroidProfile `json:"profiles,omitempty"`
	Apps     []App                      `json:"apps"`
}

type PackagePath struct {
	Package string `path:"package" maxLength:"256" pattern:"^[A-Za-z][A-Za-z0-9_]*(\\.[A-Za-z0-9_]+)+$"`
}

type DBQuery struct {
	PackagePath
	User int    `query:"user" minimum:"0" maximum:"999"`
	DB   string `query:"db" required:"true" maxLength:"1024" doc:"A database path from the list, such as data/databases/notes.db"`
}

type QueryBody struct {
	SQL string `json:"sql" minLength:"1" maxLength:"100000"`
}

var (
	errInvalid   = errors.New("appdataapi: invalid request")
	errNotFound  = errors.New("appdataapi: no such database")
	errStatement = errors.New("appdataapi: only reading statements are allowed")
	errFailed    = errors.New("appdataapi: query failed")
	errTimeout   = errors.New("appdataapi: query timed out")
)

func Register(s *api.Server, f Fleet, o Options) *Handler {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.ListWait <= 0 {
		o.ListWait = 20 * time.Second
	}
	if o.QueryWait <= 0 {
		o.QueryWait = 15 * time.Second
	}
	if o.CacheFor <= 0 {
		o.CacheFor = 30 * time.Second
	}
	if o.Parallel <= 0 {
		o.Parallel = 4
	}
	if o.MaxPackages <= 0 {
		o.MaxPackages = maxPackages
	}
	s.PrefixSchemas(reflect.TypeFor[Handler]().PkgPath(), "AppsData")
	h := &Handler{f: f, o: o, cache: map[string]cached{}}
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
	case errors.Is(err, errInvalid), errors.Is(err, sqlview.ErrInvalid), errors.Is(err, applive.ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid request")
	case errors.Is(err, errNotFound), errors.Is(err, sqlview.ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, errStatement), errors.Is(err, sqlview.ErrDenied), errors.Is(err, applive.ErrStatement):
		return huma.Error403Forbidden("only reading statements are allowed here")
	case errors.Is(err, sqlview.ErrTooLarge), errors.Is(err, errTimeout):
		return huma.Error422UnprocessableEntity("a limit was hit")
	case errors.Is(err, sqlview.ErrFailed), errors.Is(err, errFailed):
		return huma.Error422UnprocessableEntity("the statement failed")
	}
	switch deviceapi.Code(err) {
	case "not_found":
		return huma.Error404NotFound("not found")
	case "rejected":
		return huma.Error403Forbidden("only reading statements are allowed here")
	case "timeout":
		return huma.Error422UnprocessableEntity("the query timed out")
	case "bad_params", "bad_request", "invalid":
		return huma.Error422UnprocessableEntity("invalid request")
	}
	return devicesapi.Err(err)
}

func (h *Handler) register(s *api.Server) {
	api.Register(s, op("appsdata-list", http.MethodGet, "/api/v1/apps-data", "Apps on the phone with their live SQLite databases", scopeRead),
		func(ctx context.Context, in *struct {
			User int `query:"user" minimum:"0" maximum:"999"`
		},
		) (*struct{ Body PhoneData }, error) {
			out, err := h.list(ctx, in.User)
			return &struct{ Body PhoneData }{Body: out}, Err(err)
		})
	api.Register(s, op("appsdata-tables", http.MethodGet, basePath+"/tables", "Tables of one live database with columns, indexes and row counts", scopeRead),
		func(ctx context.Context, in *DBQuery) (*struct{ Body []sqlview.Table }, error) {
			if err := h.checkDB(in.Package, in.User, in.DB); err != nil {
				return nil, Err(err)
			}
			q := h.querier(in.Package, in.User, in.DB)
			t, err := sqlview.Tables(ctx, q)
			return &struct{ Body []sqlview.Table }{Body: t}, Err(err)
		})
	api.Register(s, op("appsdata-rows", http.MethodGet, basePath+"/rows", "A page of rows of one table of a live database", scopeRead),
		func(ctx context.Context, in *struct {
			DBQuery
			Table  string `query:"table" required:"true" maxLength:"1024"`
			Limit  int    `query:"limit" minimum:"0" maximum:"1000"`
			Offset int    `query:"offset" minimum:"0" maximum:"100000000"`
		},
		) (*struct{ Body sqlview.Result }, error) {
			if err := h.checkDB(in.Package, in.User, in.DB); err != nil {
				return nil, Err(err)
			}
			if in.Limit == 0 {
				in.Limit = 100
			}
			r, err := sqlview.Rows(ctx, h.querier(in.Package, in.User, in.DB), in.Table, in.Limit, in.Offset)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body sqlview.Result }{Body: r}, nil
		})
	api.Register(s, op("appsdata-query", http.MethodPost, basePath+"/query", "Run a read-only SQL statement on a live database", scopeRead),
		func(ctx context.Context, in *struct {
			DBQuery
			Body QueryBody
		},
		) (*struct{ Body sqlview.Result }, error) {
			if err := h.checkDB(in.Package, in.User, in.DB); err != nil {
				return nil, Err(err)
			}
			r, err := h.querier(in.Package, in.User, in.DB)(ctx, in.Body.SQL, nil)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body sqlview.Result }{Body: r}, nil
		})
	dl := op("appsdata-download", http.MethodGet, basePath+"/download", "Download one live database file", scopeRead)
	dl.Responses = map[string]*huma.Response{"200": {Description: "SQLite file, always application/octet-stream", Content: map[string]*huma.MediaType{"application/octet-stream": {}}}}
	api.Register(s, dl, func(ctx context.Context, in *DBQuery) (*huma.StreamResponse, error) {
		if err := h.checkDB(in.Package, in.User, in.DB); err != nil {
			return nil, Err(err)
		}
		if h.o.May != nil {
			if err := h.o.May(ctx, in.Package); err != nil {
				return nil, Err(err)
			}
		}
		conn, err := h.f.Socket(ctx, socketName)
		if err != nil {
			return nil, Err(err)
		}
		info, r, err := deviceapi.ReadAppDataFile(ctx, conn, deviceapi.AppDataRead{Package: in.Package, User: in.User, Path: in.DB})
		if err != nil {
			_ = conn.Close()
			return nil, Err(err)
		}
		_, name, _ := strings.CutLast(in.DB, "/")
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			defer conn.Close()
			hc.SetHeader("Content-Type", "application/octet-stream")
			hc.SetHeader("Content-Length", strconv.FormatInt(info.Size, 10))
			hc.SetHeader("Content-Disposition", filesapi.Attachment(name))
			hc.SetHeader("X-Content-Type-Options", "nosniff")
			hc.SetHeader("Content-Security-Policy", "sandbox; default-src 'none'")
			hc.SetHeader("Cache-Control", "no-store")
			hc.SetStatus(http.StatusOK)
			_, _ = io.Copy(hc.BodyWriter(), io.LimitReader(r, info.Size))
		}}, nil
	})
}

func (h *Handler) checkDB(pkg string, user int, db string) error {
	if !deviceapi.ValidPackage(pkg) || !deviceapi.ValidProfileUser(user) || !deviceapi.ValidAppDataPath(db) {
		return errInvalid
	}
	return nil
}

func (h *Handler) querier(pkg string, user int, db string) sqlview.Querier {
	return func(ctx context.Context, q string, args []any) (sqlview.Result, error) {
		bound, err := applive.BindReadSQL(q, args)
		if err != nil {
			return sqlview.Result{}, err
		}
		qctx, cancel := context.WithTimeout(ctx, h.o.QueryWait)
		defer cancel()
		var res deviceapi.AppQueryResult
		err = h.f.Do(qctx, func(c *deviceapi.Client) error {
			if !c.Hello().Has(feature) {
				return &deviceapi.Error{Code: "unsupported"}
			}
			var err error
			res, err = c.AppQuery(qctx, deviceapi.AppQuery{
				Package:   pkg,
				User:      user,
				DB:        db,
				SQL:       bound,
				MaxRows:   sqlview.MaxRows,
				TimeoutMs: applive.QueryTimeoutMs,
			})
			return err
		})
		if err != nil {
			return sqlview.Result{}, mapQueryErr(err)
		}
		return sqlview.Result{Columns: res.Columns, Rows: res.Rows, Truncated: res.Truncated}, nil
	}
}

func mapQueryErr(err error) error {
	switch deviceapi.Code(err) {
	case "not_found":
		return errNotFound
	case "rejected":
		return errFailed
	case "timeout":
		return errTimeout
	}
	if errors.Is(err, deviceapi.ErrInvalid) {
		return errInvalid
	}
	return err
}

func (h *Handler) list(ctx context.Context, user int) (PhoneData, error) {
	if !deviceapi.ValidProfileUser(user) {
		return PhoneData{}, errInvalid
	}
	d, err := h.f.Phone(ctx)
	if err != nil {
		return PhoneData{}, err
	}
	out := PhoneData{Online: d.State == devices.Running, User: user, Apps: []App{}}
	if !out.Online {
		return out, nil
	}
	live, labels, profiles, err := h.live(ctx, user)
	out.Profiles = profiles
	if err != nil {
		out.Error = errCode(err)
		return out, nil
	}
	for pkg, dbs := range live {
		if len(dbs) == 0 || h.o.May != nil && h.o.May(ctx, pkg) != nil {
			continue
		}
		app := App{Package: pkg, Label: labels[pkg], User: user, Databases: make([]Database, 0, len(dbs))}
		for _, db := range dbs {
			app.Databases = append(app.Databases, Database{Path: db.Path, Size: db.Size, Mtime: db.Mtime, WAL: db.WAL})
		}
		out.Apps = append(out.Apps, app)
	}
	slices.SortFunc(out.Apps, func(a, b App) int { return strings.Compare(a.Package, b.Package) })
	return out, nil
}

func errCode(err error) string {
	if c := deviceapi.Code(err); c != "" {
		return c
	}
	return "unavailable"
}

func (h *Handler) live(ctx context.Context, user int) (map[string][]deviceapi.AppDatabase, map[string]string, []deviceapi.AndroidProfile, error) {
	ctx, cancel := context.WithTimeout(ctx, h.o.ListWait)
	defer cancel()
	var pkgs []deviceapi.Package
	var apps []deviceapi.App
	var profiles []deviceapi.AndroidProfile
	supported := false
	err := h.f.Do(ctx, func(c *deviceapi.Client) error {
		if supported = c.Hello().Has(feature); !supported {
			return nil
		}
		var err error
		if pkgs, err = c.Packages(ctx, true); err != nil {
			return err
		}
		apps, _ = c.Apps(ctx, true)
		if c.Hello().Has(deviceapi.FeatureProfiles) {
			profiles, _ = c.Profiles(ctx)
		}
		return nil
	})
	if err != nil {
		return nil, nil, nil, err
	}
	if !supported {
		return nil, nil, nil, &deviceapi.Error{Code: "unsupported"}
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
			dbs, ok := h.databases(ctx, p.Package, user)
			if ok && len(dbs) > 0 {
				mu.Lock()
				out[p.Package] = dbs
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return out, labels, profiles, nil
}

func (h *Handler) databases(ctx context.Context, pkg string, user int) ([]deviceapi.AppDatabase, bool) {
	key := pkg + "@" + strconv.Itoa(user)
	now := h.o.Now()
	h.mu.Lock()
	c, ok := h.cache[key]
	h.mu.Unlock()
	if ok && now.Sub(c.at) < h.o.CacheFor {
		return c.dbs, true
	}
	var dbs []deviceapi.AppDatabase
	err := h.f.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		dbs, err = c.AppDatabasesUser(ctx, pkg, user)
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
