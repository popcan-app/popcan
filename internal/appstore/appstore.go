package appstore

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/appinstall"
	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/storepics"
)

const (
	FDroid = "fdroid"
	Play   = "play"
)

var (
	ErrNoSource = errors.New("appstore: no such source")
	ErrVersion  = errors.New("appstore: this version cannot be installed")
	// ErrInstalled: the phone has this version, so there is nothing to do.
	ErrInstalled = errors.New("appstore: this version is installed already")
)

type Pictures interface {
	Ref(raw string) string
	Get(ctx context.Context, ref string, side int) (storepics.Picture, error)
}

type closer interface{ Close() error }

type Options struct {
	// Builtin are always there, in this order.
	Builtin []catalogue.Source
	// Added are the repositories the owner added for updates; Open makes a catalogue of one, Drop forgets its files.
	Added    func(ctx context.Context) ([]appupdates.Source, error)
	Open     func(src appupdates.Source) catalogue.Source
	Drop     func(id string)
	Pictures Pictures
	// Installed are the packages on the phone with the Android profiles that have them, as last seen.
	Installed func(ctx context.Context) []deviceapi.Package
	Install   func(ctx context.Context, source, ref, pkg, name string, v catalogue.Version, by appinstall.By, how appinstall.How) (appinstall.AppJob, error)
	// Follow makes the source one Popcan looks for updates in.
	Follow func(ctx context.Context, source string)
	// News is what is new in an update of Play, which is not asked again for it.
	News func(pkg string, code int64) []catalogue.Block
}

type added struct {
	url string
	src catalogue.Source
}

type Service struct {
	o       Options
	builtin map[string]catalogue.Source

	mu    sync.Mutex
	order []string
	added map[string]added
	urls  map[string]string
}

func New(ctx context.Context, o Options) *Service {
	s := &Service{o: o, builtin: map[string]catalogue.Source{}, added: map[string]added{}, urls: map[string]string{}}
	for _, b := range o.Builtin {
		s.builtin[b.Info(ctx).ID] = b
	}
	return s
}

// sync follows the owner's list of repositories.
func (s *Service) sync(ctx context.Context) error {
	if s.o.Added == nil {
		return nil
	}
	list, err := s.o.Added(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.order = s.order[:0]
	clear(s.urls)
	for _, a := range list {
		s.urls[a.ID] = a.URL
		if appupdates.IsGitHub(a.URL) || a.URL == mainRepo {
			continue
		}
		s.order = append(s.order, a.ID)
		if have, ok := s.added[a.ID]; !ok || have.url != a.URL {
			s.drop(a.ID)
			s.added[a.ID] = added{a.URL, s.o.Open(a)}
		}
	}
	for id := range s.added {
		if !slices.Contains(s.order, id) {
			s.drop(id)
			if s.o.Drop != nil {
				s.o.Drop(id)
			}
		}
	}
	return nil
}

const mainRepo = "https://f-droid.org/repo"

func (s *Service) drop(id string) {
	a, ok := s.added[id]
	delete(s.added, id)
	if c, isCloser := a.src.(closer); ok && isCloser {
		_ = c.Close()
	}
}

func (s *Service) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.added {
		s.drop(id)
	}
	for _, b := range s.builtin {
		if c, ok := b.(closer); ok {
			_ = c.Close()
		}
	}
	return nil
}

// Find is the source with this id, as Popcan last knew the list. The update source of F-Droid leads to its catalogue.
func (s *Service) Find(id string) (catalogue.Source, bool) {
	if b, ok := s.builtin[id]; ok {
		return b, true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.urls[id] == mainRepo {
		b, ok := s.builtin[FDroid]
		return b, ok
	}
	a, ok := s.added[id]
	return a.src, ok
}

// Open is Find after a look at the owner's list, which a server that just started has not read.
func (s *Service) Open(ctx context.Context, id string) (catalogue.Source, bool) {
	src, err := s.find(ctx, id)
	return src, err == nil
}

func (s *Service) find(ctx context.Context, id string) (catalogue.Source, error) {
	if src, ok := s.builtin[id]; ok {
		return src, nil
	}
	if err := s.sync(ctx); err != nil {
		return nil, err
	}
	if src, ok := s.Find(id); ok {
		return src, nil
	}
	return nil, ErrNoSource
}

func (s *Service) Sources(ctx context.Context) ([]catalogue.Info, error) {
	if err := s.sync(ctx); err != nil {
		return nil, err
	}
	out := []catalogue.Info{}
	for _, b := range s.o.Builtin {
		out = append(out, b.Info(ctx))
	}
	s.mu.Lock()
	ids := slices.Clone(s.order)
	s.mu.Unlock()
	for _, id := range ids {
		if src, ok := s.Find(id); ok {
			out = append(out, src.Info(ctx))
		}
	}
	return out, nil
}

type StoreEntry struct {
	catalogue.Entry
	Installed bool `json:"installed" doc:"The phone has an app with this package"`
}

type StoreFound struct {
	Source string `json:"source"`
	ID     string `json:"id"`
}

type StorePage struct {
	Items       []StoreEntry     `json:"items"`
	Next        string           `json:"next,omitempty"`
	Found       *StoreFound      `json:"found,omitempty" doc:"The page a pasted store link leads to, maybe of another source"`
	Unavailable catalogue.Reason `json:"unavailable,omitempty" enum:"loading,unreachable,broken,phone-off,off,unsupported,signed-out,refused,rate-limited" doc:"Why the source cannot answer now; there are no items then"`
}

// link reads a pasted address of a store page.
func link(text string) (StoreFound, bool) {
	if !strings.HasPrefix(text, "https://") && !strings.HasPrefix(text, "http://") && !strings.HasPrefix(text, "market://") {
		return StoreFound{}, false
	}
	u, err := url.Parse(text)
	if err != nil || u.User != nil {
		return StoreFound{}, false
	}
	var f StoreFound
	switch {
	case u.Host == "play.google.com" && u.Path == "/store/apps/details", u.Scheme == "market" && u.Host == "details":
		f = StoreFound{Play, u.Query().Get("id")}
	case u.Host == "f-droid.org" || u.Host == "www.f-droid.org":
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if i := slices.Index(parts, "packages"); i >= 0 && i+1 < len(parts) {
			f = StoreFound{FDroid, parts[i+1]}
		}
	}
	return f, deviceapi.ValidPackage(f.ID)
}

func away(err error) (catalogue.Reason, bool) {
	if u, ok := errors.AsType[*catalogue.UnavailableError](err); ok {
		return u.Reason, true
	}
	return "", false
}

func (s *Service) Search(ctx context.Context, source string, q catalogue.Query) (StorePage, error) {
	src, err := s.find(ctx, source)
	if err != nil {
		return StorePage{}, err
	}
	out := StorePage{Items: []StoreEntry{}}
	q.Text = strings.TrimSpace(q.Text)
	if f, ok := link(q.Text); ok {
		out.Found = &f
		return out, nil
	}
	p, err := src.Search(ctx, q)
	if r, ok := away(err); ok {
		out.Unavailable = r
		return out, nil
	}
	if err != nil {
		return StorePage{}, err
	}
	have := s.installed(ctx)
	for _, e := range p.Items {
		s.picture(&e.Icon)
		_, ok := have[e.Package]
		out.Items = append(out.Items, StoreEntry{e, ok})
	}
	out.Next = p.Next
	return out, nil
}

func (s *Service) picture(p *catalogue.Picture) {
	p.Ref = ""
	if p.URL != "" {
		p.Ref = s.o.Pictures.Ref(p.URL)
	}
}

func (s *Service) installed(ctx context.Context) map[string]deviceapi.Package {
	out := map[string]deviceapi.Package{}
	for _, p := range s.o.Installed(ctx) {
		out[p.Package] = p
	}
	return out
}

const (
	stateNew         = "new"
	stateUpdate      = "update"
	stateInstalled   = "installed"
	stateOlder       = "older"
	stateOtherSigner = "other-signer"
	stateUnfit       = "unfit"
)

type StoreVersionState struct {
	Code  int64  `json:"code"`
	State string `json:"state" enum:"new,update,installed,older,other-signer,unfit" doc:"What installing this version would do; only new and update are possible"`
}

type StoreApp struct {
	catalogue.App
	Installed *appinstall.InstalledVersion `json:"installed,omitempty"`
	States    []StoreVersionState          `json:"states" doc:"One for every version"`
}

type StoreAppPage struct {
	App         *StoreApp        `json:"app,omitempty"`
	Unavailable catalogue.Reason `json:"unavailable,omitempty" enum:"loading,unreachable,broken,phone-off,off,unsupported,signed-out,refused,rate-limited"`
}

func stateOf(v catalogue.Version, p deviceapi.Package, there bool) string {
	switch {
	case !v.Fits:
		return stateUnfit
	case !there:
		return stateNew
	case v.Code == p.VersionCode && !p.In(0):
		return stateNew
	case v.Code == p.VersionCode:
		return stateInstalled
	case v.Code < p.VersionCode:
		return stateOlder
	case len(p.Signers) > 0 && len(v.Signers) > 0 && !slices.ContainsFunc(v.Signers, func(x string) bool { return slices.Contains(p.Signers, x) }):
		return stateOtherSigner
	}
	return stateUpdate
}

func (s *Service) App(ctx context.Context, source, id string) (StoreAppPage, error) {
	src, err := s.find(ctx, source)
	if err != nil {
		return StoreAppPage{}, err
	}
	a, err := src.App(ctx, id)
	if r, ok := away(err); ok {
		return StoreAppPage{Unavailable: r}, nil
	}
	if err != nil {
		return StoreAppPage{}, err
	}
	s.picture(&a.Icon)
	for i := range a.Screenshots {
		s.picture(&a.Screenshots[i])
	}
	out := StoreApp{App: a, States: []StoreVersionState{}}
	p, there := s.installed(ctx)[a.Package]
	if there {
		out.Installed = &appinstall.InstalledVersion{VersionCode: p.VersionCode, VersionName: p.VersionName, Signers: append([]string{}, p.Signers...), Users: p.Users}
	}
	for _, v := range a.Versions {
		out.States = append(out.States, StoreVersionState{v.Code, stateOf(v, p, there)})
	}
	return StoreAppPage{App: &out}, nil
}

type StoreReviews struct {
	catalogue.ReviewPage
	Unavailable catalogue.Reason `json:"unavailable,omitempty" enum:"loading,unreachable,broken,phone-off,off,unsupported,signed-out,refused,rate-limited"`
}

func (s *Service) Reviews(ctx context.Context, source, id, page string) (StoreReviews, error) {
	src, err := s.find(ctx, source)
	if err != nil {
		return StoreReviews{}, err
	}
	p, err := src.Reviews(ctx, id, page)
	if r, ok := away(err); ok {
		p.Items, p.Next = []catalogue.Review{}, ""
		return StoreReviews{p, r}, nil
	}
	if p.Items == nil {
		p.Items = []catalogue.Review{}
	}
	return StoreReviews{ReviewPage: p}, err
}

// Install starts the install of a version, 0 for the one the source suggests. What the client says about the app is not
// used: package, version and signer come from the source.
func (s *Service) Install(ctx context.Context, source, id string, code int64, by appinstall.By, how appinstall.How) (appinstall.AppJob, error) {
	page, err := s.App(ctx, source, id)
	if err != nil {
		return appinstall.AppJob{}, err
	}
	if page.App == nil {
		return appinstall.AppJob{}, catalogue.Unavailable(page.Unavailable)
	}
	a := page.App
	if !a.Installable {
		return appinstall.AppJob{}, ErrVersion
	}
	i := -1
	for at, v := range a.Versions {
		if v.Suggested && (code == 0 || v.Code == code) || i < 0 && code != 0 && v.Code == code && v.Fits {
			i = at
		}
	}
	if i < 0 {
		return appinstall.AppJob{}, ErrVersion
	}
	switch a.States[i].State {
	case stateNew, stateUpdate:
	case stateInstalled:
		// Another Android profile can still get what the main phone has.
		has := a.Installed.Users
		if !slices.ContainsFunc(how.Users, func(u int) bool { return !slices.Contains(has, u) }) || len(has) == 0 && !slices.ContainsFunc(how.Users, func(u int) bool { return u > 0 }) {
			return appinstall.AppJob{}, ErrInstalled
		}
	default:
		return appinstall.AppJob{}, ErrVersion
	}
	how.New = a.Installed == nil
	job, err := s.o.Install(ctx, cmp.Or(a.Source, source), id, a.Package, cmp.Or(a.Name, a.Package), a.Versions[i], by, how)
	if err == nil && s.o.Follow != nil {
		s.o.Follow(ctx, source)
	}
	return job, err
}

// News is what a source says is new in a version, as far as it knows it already. source is an update source.
func (s *Service) News(ctx context.Context, source, pkg string, code int64) []catalogue.Block {
	if source == Play {
		return s.o.News(pkg, code)
	}
	s.mu.Lock()
	_, known := s.urls[source]
	s.mu.Unlock()
	if !known && s.sync(ctx) != nil {
		return []catalogue.Block{}
	}
	src, ok := s.Find(source)
	if !ok {
		return []catalogue.Block{}
	}
	a, err := src.App(ctx, pkg)
	if err != nil {
		return []catalogue.Block{}
	}
	for _, v := range a.Versions {
		if v.Code == code && v.WhatsNew != nil {
			return v.WhatsNew
		}
	}
	return []catalogue.Block{}
}
