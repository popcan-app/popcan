package serverapps

import (
	"cmp"
	"context"
	"errors"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/barcode"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// CodeEngine is a machine whose engine refuses to run anything, whatever the app.
	CodeEngine = "engine"
	// CodeRegistry is a registry that did not give an image, CodeRegistryLimit one that gives no more for a while.
	CodeRegistry      = "registry"
	CodeRegistryLimit = "registry-limit"
	// CodePart is an app whose page answers while another part of it was given up. The app counts as running.
	CodePart = "part-ended"
	// CodeAddress is an app that needs its own address to start while it has none.
	CodeAddress = "address"
	// CodeSecure is an app that needs a secure address (spec.Web.Secure) while there is none.
	CodeSecure = "secure"
	// CodeBroken is a checked app that failed its last test.
	CodeBroken = "broken"
)

var (
	// ErrSecure: the page of the app works only at a secure address, and there is none.
	ErrSecure = errors.New("serverapps: the app needs a secure address")
	// ErrBroken: the app failed the last test of its shelf.
	ErrBroken = errors.New("serverapps: this app does not work at the moment")

	errAddress = errors.New("serverapps: the app needs its own address and has none")
)

// Checked says whether the file of an app is that of a pack Popcan checked. It is worked out from the bytes and stands in no file.
type Checked string

const (
	// CheckedAsIs has nothing beside the file but its memory and the name of its page.
	CheckedAsIs    Checked = "checked"
	CheckedChanged Checked = "changed"
)

type CardKind string

const (
	// CardPassword: Popcan made the account. CardSignup: the first person to sign up owns the app. CardFile: all there is are
	// words of the file.
	CardPassword CardKind = "password"
	CardSignup   CardKind = "signup"
	CardFile     CardKind = "file"
)

// ServerAppCard is what the owner needs at the first Open, and later on the page of the app. Nobody else gets it.
type ServerAppCard struct {
	Kind    CardKind `json:"kind" enum:"password,signup,file"`
	Login   string   `json:"login,omitempty" doc:"Goes with password"`
	Secret  string   `json:"secret,omitempty" doc:"The name of the password, for server-apps-secret-show"`
	Says    string   `json:"says,omitempty" doc:"What the file says, plain text of a stranger. Goes with file"`
	Refused bool     `json:"refused,omitempty" doc:"The app did not take this sign-in when Popcan tried it. It is tried again at the next start"`
	Seen    int64    `json:"seen" doc:"When the owner saw it first, 0 when they did not yet"`
}

type Missing string

const (
	MissingMemory    Missing = "memory"
	MissingDisk      Missing = "disk"
	MissingProcessor Missing = "processor"
	MissingSecure    Missing = "secure"
)

// ServerAppOffer is a checked app before it is installed.
type ServerAppOffer struct {
	App string `json:"app"`
	ServerAppFound
	Title     string        `json:"title"`
	Icon      string        `json:"icon"`
	Purpose   shelf.Purpose `json:"purpose" enum:"photos,films,files,documents,audiobooks,music,shares,recipes,notes,news,bookmarks,passwords"`
	Text      string        `json:"text" doc:"What it does, in one sentence"`
	Download  int64         `json:"download" doc:"Bytes"`
	Disk      int64         `json:"disk" doc:"What it needs on the disk to begin with, in bytes"`
	Memory    int64         `json:"memory" doc:"The room it needs beside the other apps, in bytes"`
	Shared    []string      `json:"shared" doc:"The shared folders it wants"`
	Secure    bool          `json:"secure" doc:"Its page works only at a secure address"`
	Missing   []Missing     `json:"missing" enum:"memory,disk,processor,secure" doc:"What this server lacks for it; empty when it fits. What is not known is not missing"`
	Broken    bool          `json:"broken" doc:"It failed its last test and cannot be installed now"`
	Installed bool          `json:"installed" doc:"An app of this name is here already"`
	Kept      bool          `json:"kept,omitempty" doc:"It was removed, and its data is still here: it can be brought back"`
	Source    string        `json:"source,omitempty" doc:"Only when the pack brings more than the app and is not added yet: it has to be added as a whole then, by this source and the name of the app. A draft of its file is 409 with the code pack"`
	Parts     int           `json:"parts" doc:"How many parts there are to choose from. Memory and download count those that are on at first"`
}

// ServerShelf is the apps Popcan checked, and what fits this server beside its phone.
type ServerShelf struct {
	Apps     []ServerAppOffer `json:"apps"`
	Room     ServerAppRoom    `json:"room"`
	Featured string           `json:"featured" doc:"The checked app the shop shows large, chosen with each release"`
	Start    []string         `json:"start" doc:"Checked apps that are a good start while none is installed, at most six"`
	Fits     *ShelfFits       `json:"fits,omitempty" doc:"What fits the memory of this server, counted as if no app ran; absent when that is not known"`
}

type ShelfFits struct {
	Memory int64    `json:"memory" doc:"All memory of this server, in bytes"`
	Small  int      `json:"small" doc:"How many of the apps that need least run at once beside the phone"`
	All    bool     `json:"all" doc:"All of the apps run at once"`
	TooBig []string `json:"tooBig" doc:"The titles of the apps that do not fit even alone"`
	Enough int64    `json:"enough" doc:"The memory of a server on which each of them fits, in bytes; 0 when none is too big"`
}

// fits says what the memory is good for, without the apps that need a secure address there is none for. Servers are sold in powers of two and see a sixteenth less of it.
func fits(offers []ServerAppOffer, memory, room int64) *ShelfFits {
	offers = slices.DeleteFunc(slices.Clone(offers), func(o ServerAppOffer) bool {
		return slices.Contains(o.Missing, MissingSecure)
	})
	if len(offers) == 0 || memory <= 0 || room <= 0 {
		return nil
	}
	out := ShelfFits{Memory: memory, TooBig: []string{}}
	needs := []int64{}
	for _, o := range offers {
		needs = append(needs, o.Memory)
		if o.Memory > room {
			out.TooBig = append(out.TooBig, o.Title)
		}
	}
	slices.Sort(needs)
	for left := room; out.Small < len(needs) && needs[out.Small] <= left; out.Small++ {
		left -= needs[out.Small]
	}
	out.All = out.Small == len(needs)
	if len(out.TooBig) > 0 {
		for out.Enough = 1 << 30; out.Enough/16*15 < memory-room+needs[len(needs)-1]; {
			out.Enough *= 2
		}
	}
	return &out
}

type ServerAppOffered struct {
	ServerAppOffer
	Files    ServerAppFiles      `json:"files" doc:"With the parts that are on at first written into the override"`
	About    ServerAppAbout      `json:"about"`
	Include  []ServerAppInclude  `json:"include" doc:"What can be switched on and off; empty for most apps"`
	Pages    []ServerAppPage     `json:"pages" doc:"What it opens with the parts that are on at first; empty for an app with one page"`
	Steps    []string            `json:"steps" doc:"What to do first, in order"`
	Know     []string            `json:"know" doc:"What is good to know before choosing it"`
	GoesWith []ServerAppGoesWith `json:"goesWith"`
	Similar  []ServerAppSimilar  `json:"similar" doc:"Other apps of the sources here that do the same job, whichever of the two says so"`
}

// ServerAppAbout is what the page of an app says beside its sentence. What is not known is empty.
type ServerAppAbout struct {
	Does        []string          `json:"does" doc:"What it does, one sentence each"`
	Phones      string            `json:"phones" doc:"Which apps for phones there are, in one sentence"`
	Version     string            `json:"version" doc:"The version its file names, for a checked app the one Popcan tested"`
	MadeBy      []ServerAppMadeBy `json:"madeBy" doc:"Its programs and who makes them; empty when that is not known"`
	Packager    string            `json:"packager" doc:"Who wrote its file for the public list, plain text of a stranger"`
	Docs        string            `json:"docs" doc:"Its documentation, an https address"`
	Support     string            `json:"support" doc:"Where its makers answer questions, an https address"`
	LicenceAt   string            `json:"licenceAt" doc:"Where the licence was read, an https address; only for an app of the public list"`
	LicenceRead string            `json:"licenceRead" doc:"The day it was read, as 2026-12-30"`
	Reach       []ServerAppReach  `json:"reach" doc:"What it may reach, worked out from its file with every part on. What is not here it cannot reach"`
}

type ReachKind string

const (
	ReachOwn      ReachKind = "own"
	ReachShared   ReachKind = "shared"
	ReachInternet ReachKind = "internet"
	ReachApp      ReachKind = "app"
	ReachOutside  ReachKind = "outside"
)

type ServerAppReach struct {
	Kind    ReachKind `json:"kind" enum:"own,shared,internet,app,outside" doc:"own is its folder on this server, app another app, outside that people reach it from the internet"`
	Subject string    `json:"subject" doc:"The shared folder, . for all of them, or the other app"`
	Write   bool      `json:"write"`
	Text    string    `json:"text" doc:"What it does with that, in one sentence; empty for an app Popcan did not check"`
}

// ShelfService is the part of Service for the apps Popcan checked and for the first sign-in to any app.
type ShelfService interface {
	Shelf(ctx context.Context) (ServerShelf, error)
	Offered(ctx context.Context, app string) (ServerAppOffered, error)
	More(ctx context.Context) (ServerShelfMore, error)
	MoreOffered(ctx context.Context, app string) (ServerAppMoreOffered, error)
	Icon(ctx context.Context, app string) ([]byte, error)
	Picture(ctx context.Context, app string, n int) (b []byte, kind string, err error)
	SeeCard(ctx context.Context, app string) (ServerAppDetail, error)
	SeeSteps(ctx context.Context, app string) (ServerAppDetail, error)
}

func offeredFiles(a shelf.App) ServerAppFiles {
	return ServerAppFiles{Compose: a.Compose, Override: AtFirst(a.Compose), Own: OwnOf(a.Files, nil)}
}

func (m *Manager) offer(ctx context.Context, k PackApp, room ServerAppRoom, secure bool) (ServerAppOffer, error) {
	a, f := k.App, offeredFiles(k.App)
	if _, lines := m.parse(ctx, a.Name, f); spec.Blocked(lines) {
		return ServerAppOffer{}, shelf.ErrShelf
	}
	p := m.guessed(ctx, a.Name, f)
	out := ServerAppOffer{
		App: a.Name, Title: p.Title, Icon: p.Icon, Purpose: a.Purpose, Text: a.Text, Disk: a.Disk, Memory: p.Memory(), Parts: len(p.Parts),
		Shared: wantsShared(p), Secure: p.Web != nil && p.Web.Secure, Broken: a.Broken,
		ServerAppFound: m.found(ctx, a.Name, k.Trusted, string(a.Purpose), a.Words, a.Replaces),
	}
	if k.Beside {
		out.Source = k.Source
	}
	running := []string{}
	for _, s := range p.Services {
		running = append(running, s.Name)
	}
	out.Download = a.Fetches(m.whole(ctx, a.Name, f), running...)
	if out.Title == "" {
		out.Title = cmp.Or(a.Title, a.Name)
	}
	out.Missing = lacks(room, out.Memory, out.Disk, a.Processors, out.Secure && !secure)
	var err error
	out.Installed, out.Kept, err = m.here(ctx, a.Name)
	return out, err
}

func (m *Manager) Shelf(ctx context.Context) (ServerShelf, error) {
	apps := m.packApps(ctx)
	is := func(app string) bool {
		return slices.ContainsFunc(apps, func(p PackApp) bool { return p.Trusted && p.App.Name == app })
	}
	front := m.o.Shelf.Front()
	out := ServerShelf{Apps: []ServerAppOffer{}, Start: append([]string{}, slices.DeleteFunc(front.Start, func(app string) bool { return !is(app) })...)}
	if is(front.Featured) {
		out.Featured = front.Featured
	}
	if len(apps) == 0 {
		return out, nil
	}
	room, secure := m.room(ctx, "", ""), m.o.Secure(ctx)
	out.Room = room
	for _, a := range apps {
		o, err := m.offer(ctx, a, room, secure)
		if errors.Is(err, shelf.ErrShelf) {
			m.warn(ctx, "a server app of a pack is not offered", a.App.Name, err)
			continue
		}
		if err != nil {
			return out, err
		}
		if o.App == out.Featured {
			o.Pictures = m.pictures(ctx, o.App, 1)
		}
		out.Apps = append(out.Apps, o)
	}
	out.Fits = fits(out.Apps, m.o.Memory(ctx), m.o.Room(ctx, "").Memory)
	return out, nil
}

func (m *Manager) Offered(ctx context.Context, app string) (ServerAppOffered, error) {
	k, ok := m.packOf(ctx, app)
	if !ok {
		return ServerAppOffered{}, ErrNotFound
	}
	a := k.App
	o, err := m.offer(ctx, k, m.room(ctx, "", ""), m.o.Secure(ctx))
	o.Pictures = m.pictures(ctx, a.Name, shelf.MaxPictures)
	if err != nil {
		return ServerAppOffered{}, err
	}
	f := offeredFiles(a)
	p, all := m.guessed(ctx, a.Name, f), m.whole(ctx, a.Name, f)
	with, err := m.goesWith(ctx, a)
	similar, bad := m.similarTo(ctx, a)
	return ServerAppOffered{
		ServerAppOffer: o, Files: f, About: about(o.Title, all, a.About, m.factsOf(ctx, a.Name)), Include: includes(p, all, f, a, false),
		Pages: pagesOf(a.Name, p, a, func(string) bool { return false }), Steps: append([]string{}, a.Steps...), Know: append([]string{}, a.Know...), GoesWith: with, Similar: similar,
	}, errors.Join(err, bad)
}

// PhonesOf is what the pack an app came from says about apps for phones, or nothing.
func (m *Manager) PhonesOf(ctx context.Context, app string) string {
	r, err := m.find(ctx, app)
	if err != nil || m.runsFromPack(ctx, r) == nil {
		return ""
	}
	k, _ := m.packOf(ctx, app)
	return k.App.About.Phones
}

// cardOf is nil when there is nothing to say about the first sign-in.
func cardOf(p spec.Plan, f ServerAppFiles, row db.ServerApp) *ServerAppCard {
	c := ServerAppCard{Seen: row.CardSeenAt}
	switch {
	case p.Admin != nil:
		c.Kind, c.Login, c.Refused = CardPassword, p.Admin.Login, row.CardRefusedAt > 0
		for _, s := range p.Secrets {
			if s.Ref == p.Admin.Password {
				c.Secret = s.Name
			}
		}
	case p.First == spec.FirstSignup:
		c.Kind = CardSignup
	default:
		if c.Kind, c.Says = CardFile, compose.Tips([]byte(f.Compose)); c.Says == "" {
			return nil
		}
	}
	return &c
}

// cardOfRunning reads the file of the plan that runs: a draft of somebody else does not speak for the app.
func (m *Manager) cardOfRunning(ctx context.Context, r record) (*ServerAppCard, error) {
	k, err := m.owners(ctx, r.ID, r.runs.plan)
	switch {
	case err == nil && k.secret == ownersSecret:
		return &ServerAppCard{Kind: CardPassword, Login: k.login, Secret: k.secret, Seen: r.CardSeenAt}, nil
	case err != nil && !errors.Is(err, ErrNoSignIn):
		return nil, err
	}
	var said ServerAppFiles
	if p := r.runs.plan; p.Admin == nil && p.First == "" {
		var err error
		if said, err = m.o.Files.Get(ctx, r.ID, r.runs.Tree); err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}
	return cardOf(r.runs.plan, said, r.ServerApp), nil
}

// qrOf is empty for an address that only the computer it opens on can use.
func qrOf(opens string) []string {
	u, err := url.Parse(opens)
	if err != nil || u.Hostname() == "" || u.Hostname() == "localhost" || strings.HasSuffix(u.Hostname(), ".localhost") {
		return nil
	}
	if a, err := netip.ParseAddr(u.Hostname()); err == nil && a.Unmap().IsLoopback() {
		return nil
	}
	code, err := barcode.Encode(barcode.QR, opens, barcode.Options{})
	if err != nil {
		return nil
	}
	return code.Modules
}

func (m *Manager) SeeCard(ctx context.Context, app string) (ServerAppDetail, error) {
	if _, err := m.o.Store.Q.ServerAppCardSeen(ctx, db.ServerAppCardSeenParams{Now: m.o.Now().Unix(), ID: app}); err != nil {
		return ServerAppDetail{}, err
	}
	m.ring()
	return m.Get(ctx, app)
}

func (m *Manager) SeeSteps(ctx context.Context, app string) (ServerAppDetail, error) {
	if _, err := m.o.Store.Q.ServerAppStepsSeen(ctx, db.ServerAppStepsSeenParams{Now: m.o.Now().Unix(), ID: app}); err != nil {
		return ServerAppDetail{}, err
	}
	m.ring()
	return m.Get(ctx, app)
}

var shelfCodes = []struct {
	err  error
	code string
}{
	{run.ErrEngine, CodeEngine},
	{run.ErrHost, CodeHost},
	{run.ErrRefused, CodeRefuses},
	{run.ErrRegistry, CodeRegistry},
	{run.ErrRegistryLimit, CodeRegistryLimit},
	{errAddress, CodeAddress},
	{ErrSecure, CodeSecure},
	{ErrBroken, CodeBroken},
}
