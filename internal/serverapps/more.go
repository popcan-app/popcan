package serverapps

import (
	"context"
	"net/url"
	"path"
	"runtime"
	"slices"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const shelfPath = "/api/v1/server-shelf"

// ServerAppPicture is a picture of an app that this server gives out. Width and height are for the room it takes.
type ServerAppPicture struct {
	Path   string `json:"path" doc:"A path of this server, for an image in the panel"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// ServerAppFound is what a search in the shop goes by, and what the shop shows of an app.
type ServerAppFound struct {
	Checked  bool               `json:"checked" doc:"Popcan tested this app itself. false: it comes from a public list, and nobody of Popcan tested it"`
	Category string             `json:"category" doc:"The id of one of the categories of server-shelf-more"`
	Words    []string           `json:"words" doc:"English words that find it beside its title and its text"`
	Replaces []string           `json:"replaces" doc:"Services it can stand in for"`
	IconPath string             `json:"iconPath,omitempty" doc:"Its icon as WebP, a path of this server; absent when there is none"`
	Pictures []ServerAppPicture `json:"pictures" doc:"Of the public list or its maker, at most three. A list has only the first one of its featured app. This server gets each when it is first asked for, so it can be missing"`
}

// ServerAppMore is an app of the public list before it is installed.
type ServerAppMore struct {
	App string `json:"app"`
	ServerAppFound
	Title      string          `json:"title"`
	Kind       string          `json:"kind" doc:"What it is for, finer than the category"`
	Text       string          `json:"text" doc:"What it does, in one sentence of Popcan's own"`
	Lost       string          `json:"lost,omitempty" doc:"What it does without here, in one sentence"`
	Processors []string        `json:"processors" enum:"amd64,arm64" doc:"The processors all of its images exist for"`
	Memory     int64           `json:"memory" doc:"The room it needs beside the other apps, in bytes; a guess when its file says nothing"`
	Shared     []string        `json:"shared" doc:"The shared folders it wants"`
	Page       bool            `json:"page" doc:"It has a page to open. false: it only works for other apps"`
	Secure     bool            `json:"secure" doc:"Its page works only at a secure address"`
	Known      *ServerAppKnown `json:"known,omitempty" doc:"It starts with a password everybody knows"`
	Missing    []Missing       `json:"missing" enum:"memory,disk,processor,secure" doc:"What this server lacks for it. What is not known is not missing"`
	Installed  bool            `json:"installed" doc:"An app of this name is here already"`
	Kept       bool            `json:"kept,omitempty" doc:"It was removed, and its data is still here: it can be brought back"`
}

type ServerShelfCategory struct {
	ID    string   `json:"id"`
	Words []string `json:"words" doc:"English words that find it"`
}

type ServerShelfSource struct {
	Name      string `json:"name"`
	Page      string `json:"page"`
	Licence   string `json:"licence"`
	LicenceAt string `json:"licenceAt" doc:"Its text"`
}

// ServerShelfMore is the second group of the shop.
type ServerShelfMore struct {
	Apps       []ServerAppMore       `json:"apps"`
	Categories []ServerShelfCategory `json:"categories" doc:"In the order the shop shows them. They hold the checked apps too"`
	Source     ServerShelfSource     `json:"source" doc:"The public list the apps are from"`
	Room       ServerAppRoom         `json:"room"`
}

type ServerAppMoreOffered struct {
	ServerAppMore
	Files ServerAppFiles `json:"files" doc:"The file of the list and what Popcan changes in it, for server-apps-draft-put. That call asks the registries of its images, so it belongs behind Install"`
	File  string         `json:"file" doc:"Where the list has this file"`
	About ServerAppAbout `json:"about"`
}

// listedApp is an app of the list whose file the reader takes.
type listedApp struct {
	shelf.Other
	files ServerAppFiles
	plan  spec.Plan
}

// Refused is an offered app of the list whose file the reader does not take, with what it said.
type Refused struct {
	App   string
	Lines []spec.Line
}

// readList reads the files of the list as any file of a stranger. Values the owner still has to give refuse none.
func readList(s *shelf.Shelf) (taken []listedApp, refused []Refused, err error) {
	for _, o := range s.Offered() {
		file, mend, err := s.Listed(o.Name)
		if err != nil {
			return nil, nil, err
		}
		x := listedApp{Other: o, files: ServerAppFiles{Compose: string(compose.Visible([]byte(file))), Override: mend}}
		vars := compose.Vars{App: o.Name, TZ: "UTC", PUID: appUser, PGID: appUser, Answers: map[string]string{}}
		read := func() (spec.Plan, []spec.Line) {
			return compose.Read(compose.Files{Compose: []byte(x.files.Compose), Override: []byte(mend)}, vars)
		}
		p, lines := read()
		if open := spec.Unanswered(lines); len(open) > 0 {
			for _, name := range open {
				vars.Answers[name] = "x"
			}
			p, lines = read()
		}
		if spec.Blocked(lines) || p.App != o.Name {
			refused = append(refused, Refused{o.Name, lines})
			continue
		}
		x.plan = p
		taken = append(taken, x)
	}
	return taken, refused, nil
}

func (m *Manager) found(ctx context.Context, app string, checked bool, of string, words, replaces []string) ServerAppFound {
	return ServerAppFound{Checked: checked, Category: m.o.Shelf.Category(of), Words: append([]string{}, words...), Replaces: append([]string{}, replaces...), IconPath: m.iconPath(ctx, app), Pictures: []ServerAppPicture{}}
}

func (m *Manager) iconPath(ctx context.Context, app string) string {
	if p, ok := m.packOf(ctx, app); (!ok || len(p.App.Icon) == 0) && !m.o.Shelf.HasIcon(app) {
		return ""
	}
	return shelfPath + "/icons/" + app
}

func wantsShared(p spec.Plan) []string {
	out := []string{}
	for _, w := range p.Wishes() {
		if (w.Code == spec.SharedFolder || w.Code == spec.AllShared) && !slices.Contains(out, w.Subject) {
			out = append(out, w.Subject)
		}
	}
	return out
}

func lacks(room ServerAppRoom, memory, disk int64, processors []string, secure bool) []Missing {
	out := []Missing{}
	for _, x := range []struct {
		what  Missing
		lacks bool
	}{
		{MissingMemory, room.Memory > 0 && room.Memory < memory},
		{MissingDisk, room.Disk > 0 && room.Disk < disk},
		{MissingProcessor, !slices.Contains(processors, runtime.GOARCH)},
		{MissingSecure, secure},
	} {
		if x.lacks {
			out = append(out, x.what)
		}
	}
	return out
}

func (m *Manager) here(ctx context.Context, app string) (installed, kept bool, err error) {
	row, err := some(m.o.Store.Q.ServerAppGet(ctx, app))
	if row == nil {
		return false, false, err
	}
	kept = State(row.State) == Removed
	return !kept && State(row.State) != Draft, kept, err
}

func (m *Manager) more(ctx context.Context, x listedApp, room ServerAppRoom, secure bool) (ServerAppMore, error) {
	needs := x.plan.Web != nil && x.plan.Web.Secure
	out := ServerAppMore{
		App: x.Name, ServerAppFound: m.found(ctx, x.Name, false, x.Kind, x.Words, x.Replaces), Title: x.Title, Kind: x.Kind, Text: x.Text, Lost: x.Lost,
		Processors: x.Processors, Memory: x.plan.Memory(), Shared: wantsShared(x.plan), Page: x.plan.Web != nil, Secure: needs, Known: knownFor(shelf.KnownOf(x.plan)),
	}
	out.Missing = lacks(room, out.Memory, 0, x.Processors, needs && !secure)
	var err error
	out.Installed, out.Kept, err = m.here(ctx, x.Name)
	return out, err
}

// More asks nobody outside this server.
func (m *Manager) More(ctx context.Context) (ServerShelfMore, error) {
	out := ServerShelfMore{Apps: []ServerAppMore{}, Categories: []ServerShelfCategory{}, Source: m.source()}
	for _, c := range m.o.Shelf.Categories() {
		out.Categories = append(out.Categories, ServerShelfCategory{ID: c.ID, Words: append([]string{}, c.Words...)})
	}
	taken, err := m.others(ctx)
	if err != nil {
		return out, err
	}
	room, secure := m.room(ctx, "", ""), m.o.Secure(ctx)
	out.Room = room
	for _, x := range taken {
		a, err := m.more(ctx, x, room, secure)
		if err != nil {
			return out, err
		}
		out.Apps = append(out.Apps, a)
	}
	return out, nil
}

func (m *Manager) MoreOffered(ctx context.Context, app string) (ServerAppMoreOffered, error) {
	taken, err := m.others(ctx)
	if err != nil {
		return ServerAppMoreOffered{}, err
	}
	i := slices.IndexFunc(taken, func(x listedApp) bool { return x.Name == app })
	if i < 0 {
		return ServerAppMoreOffered{}, ErrNotFound
	}
	a, err := m.more(ctx, taken[i], m.room(ctx, "", ""), m.o.Secure(ctx))
	a.Pictures = m.pictures(ctx, app, shelf.MaxPictures)
	src := m.o.Shelf.Source()
	at := &url.URL{Path: path.Join("blob", src.Commit, "Apps", taken[i].Path)}
	return ServerAppMoreOffered{ServerAppMore: a, Files: taken[i].files, File: src.Page + "/" + at.EscapedPath(), About: about(a.Title, taken[i].plan, shelf.About{}, m.o.Shelf.Facts(app))}, err
}

// others are the apps of the public list without those a pack has.
func (m *Manager) others(ctx context.Context) ([]listedApp, error) {
	all, err := m.listed()
	packs := m.packApps(ctx)
	return slices.DeleteFunc(slices.Clone(all), func(x listedApp) bool {
		return slices.ContainsFunc(packs, func(p PackApp) bool { return p.App.Name == x.Name })
	}), err
}

func (m *Manager) Icon(ctx context.Context, app string) ([]byte, error) {
	if p, ok := m.packOf(ctx, app); ok && len(p.App.Icon) > 0 {
		return p.App.Icon, nil
	}
	b, ok := m.o.Shelf.Icon(app)
	if !ok {
		return nil, ErrNotFound
	}
	return b, nil
}
