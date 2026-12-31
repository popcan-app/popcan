package serverapps

import (
	"context"
	"maps"
	"net/url"
	"slices"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// ServerAppInclude is something of an app the owner switches on and off.
type ServerAppInclude struct {
	ID       string   `json:"id"`
	Name     string   `json:"name" doc:"Plain text of whoever wrote the file, as text is"`
	Text     string   `json:"text" doc:"What it is good for and what it costs, in one sentence"`
	Program  string   `json:"program,omitempty" doc:"The name of the program behind it, absent when no pack says it"`
	Use      bool     `json:"use" doc:"It is on"`
	New      bool     `json:"new,omitempty" doc:"It came with a later version of the installed app, and the owner has not chosen yet"`
	Needs    []string `json:"needs" doc:"Ids of others. At least one of them has to be on"`
	Services []string `json:"services"`
	Memory   int64    `json:"memory" doc:"The room it needs, in bytes, also while it is off; 0 when that is not known"`
	Download int64    `json:"download" doc:"What it adds to the download, in bytes; 0 when that is not known"`
	Data     bool     `json:"data" doc:"It keeps data of its own in the folders of the app once it has run, also while it is off"`
}

// ServerAppSwitch is a part that is switched when an app goes back to an earlier state.
type ServerAppSwitch struct {
	ID   string `json:"id"`
	Name string `json:"name" doc:"Plain text of whoever wrote the file"`
	Use  bool   `json:"use" doc:"It would be on. false: it would be off, and what it has kept since then goes"`
}

func switchesTo(now, then spec.Plan) []ServerAppSwitch {
	out := []ServerAppSwitch{}
	for _, x := range spec.Switched(now, then) {
		out = append(out, ServerAppSwitch{x.ID, x.Name, x.Use})
	}
	return out
}

// switchesOf compares what runs with a plan of the app, by its hash or else by its files.
func (m *Manager) switchesOf(ctx context.Context, r record, hash, tree string) []ServerAppSwitch {
	if r.runs == nil || State(r.State) == Removed || r.Plan == hash {
		return nil
	}
	row, err := some(m.o.Store.Q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: r.ID, Hash: hash}))
	if err != nil {
		return nil
	}
	if k := opened(row); k != nil {
		return switchesTo(r.runs.plan, k.plan)
	}
	if tree == "" {
		return nil
	}
	f, err := m.o.Files.Get(ctx, r.ID, tree)
	if err != nil {
		return nil
	}
	if p, lines := m.parse(ctx, r.ID, f); p.App == r.ID && !spec.Blocked(lines) {
		return switchesTo(r.runs.plan, p)
	}
	return nil
}

// ServerAppPage is one of several pages of an app.
type ServerAppPage struct {
	Service string `json:"service"`
	Title   string `json:"title" doc:"Plain text of whoever wrote the file"`
	Program string `json:"program,omitempty" doc:"The name of the program behind it, absent when no pack says it"`
	Path    string `json:"path" doc:"Where the panel opens it, a path of this server"`
	Up      bool   `json:"up" doc:"Its program runs and is well. In the list of apps that is said of the app as a whole"`
}

// ServerAppGoesWith is another app of the shop this one goes well with.
type ServerAppGoesWith struct {
	Pack     string `json:"pack"`
	Title    string `json:"title"`
	IconPath string `json:"iconPath,omitempty"`
	Text     string `json:"text" doc:"Why, in one sentence"`
	Here     bool   `json:"here" doc:"It is installed"`
}

// ServerAppMadeBy is a program of an app and who makes it. What is not known is empty.
type ServerAppMadeBy struct {
	Name    string `json:"name"`
	Service string `json:"service,omitempty" doc:"The service it runs in, absent when that is not known"`
	Site    string `json:"site" doc:"The maker's site, an https address"`
	Code    string `json:"code" doc:"Where its source is, an https address"`
	Maker   string `json:"maker" doc:"Who makes it, as the pack, the public list or the maker says it: plain text of a stranger"`
	Licence string `json:"licence" doc:"The short name of its licence, such as AGPL-3.0"`
}

const (
	openPath  = "/open/"
	pageQuery = "page"
)

// OpenPath is where the panel opens a page of an app, the main one without a service.
func OpenPath(app, service string) string {
	at := openPath + url.PathEscape(app)
	if service != "" {
		at += "?" + url.Values{pageQuery: {service}}.Encode()
	}
	return at
}

func programOf(by []packfile.MadeBy, services ...string) string {
	for _, s := range services {
		if i := slices.IndexFunc(by, func(m packfile.MadeBy) bool { return m.RunsIn() == s }); i >= 0 {
			return by[i].Name
		}
	}
	return ""
}

// AtFirst is the override of an app nobody has chosen parts of yet, empty for one without parts.
func AtFirst(file string) string {
	b, err := compose.SetChoices(nil, compose.Defaults([]byte(file)), nil)
	if err != nil {
		return ""
	}
	return string(b)
}

// wished writes the parts somebody wants into the override, and for an app that is not installed also those that are on at
// first, once. A file it cannot be written into is refused by the reader.
func wished(f ServerAppFiles, isNew bool) (ServerAppFiles, error) {
	wish := f.Wish
	f.Wish = nil
	uses, now := compose.Defaults([]byte(f.Compose)), compose.Choices([]byte(f.Override))
	chosen := false
	for id := range uses {
		_, has := now[id]
		chosen = chosen || has
	}
	first := isNew && !chosen && len(uses) > 0
	if len(wish) == 0 && !first {
		return f, nil
	}
	for id := range wish {
		if _, ok := uses[id]; !ok {
			return f, ErrInvalid
		}
	}
	for id := range uses {
		if !first {
			uses[id] = now[id]
		}
	}
	maps.Copy(uses, wish)
	if b, err := compose.SetChoices([]byte(f.Override), uses, nil); err == nil {
		f.Override = string(b)
	}
	return f, nil
}

// Carried are the lines of an override for a newer file of the pack, next. A part that has no line and holds a program that
// runs is on, so that nothing stops; another one stays without a line, and lines of parts that are gone go. An app that does
// not run gets what is on at first.
func Carried(next ServerAppFiles, runs spec.Plan) string {
	if len(runs.Services) == 0 {
		f, _ := wished(ServerAppFiles{Compose: next.Compose, Override: next.Override}, true)
		return f.Override
	}
	uses, now := map[string]bool{}, compose.Choices([]byte(next.Override))
	for id, services := range compose.PartServices([]byte(next.Compose)) {
		use, has := now[id]
		ran := slices.ContainsFunc(services, func(s string) bool { _, ok := runs.Service(s); return ok })
		if has || ran {
			uses[id] = use || !has
		}
	}
	if len(uses)+len(now) == 0 {
		return next.Override
	}
	b, err := compose.SetChoices([]byte(next.Override), uses, nil)
	if err != nil {
		return next.Override
	}
	return string(b)
}

// PartsAlone is an override with its lines of parts and nothing else.
func PartsAlone(override string) string {
	b, err := compose.SetChoices(nil, compose.Choices([]byte(override)), nil)
	if err != nil {
		return ""
	}
	return string(b)
}

// whole is the plan with every part on, the zero one when the file cannot have that.
func (m *Manager) whole(ctx context.Context, app string, f ServerAppFiles) spec.Plan {
	all := compose.Defaults([]byte(f.Compose))
	for id := range all {
		all[id] = true
	}
	b, err := compose.SetChoices([]byte(f.Override), all, nil)
	if err != nil {
		return spec.Plan{}
	}
	f.Override = string(b)
	return m.guessed(ctx, app, f)
}

// guessed is the plan of a file whose questions nobody has answered yet, to say what it is like.
func (m *Manager) guessed(ctx context.Context, app string, f ServerAppFiles) spec.Plan {
	p, lines := m.parse(ctx, app, f)
	open := spec.Unanswered(lines)
	if len(open) == 0 {
		return p
	}
	answers := map[string]string{}
	maps.Copy(answers, f.Answers)
	for _, name := range open {
		answers[name] = "x"
	}
	f.Answers = answers
	p, _ = m.parse(ctx, app, f)
	return p
}

// includes are the parts of a plan made from these files, in the order of the file. all is that plan with every part on.
func includes(p, all spec.Plan, f ServerAppFiles, from shelf.App, installed bool) []ServerAppInclude {
	out := []ServerAppInclude{}
	if len(p.Parts) == 0 {
		return out
	}
	chosen, always := compose.Choices([]byte(f.Override)), []string{}
	for _, s := range all.Services {
		if !slices.ContainsFunc(p.Parts, func(x spec.AppPart) bool { return slices.Contains(x.Services, s.Name) }) {
			always = append(always, s.Name)
		}
	}
	for _, x := range p.Parts {
		_, has := chosen[x.ID]
		out = append(out, ServerAppInclude{
			ID: x.ID, Name: x.Name, Text: x.Text, Use: x.Use, New: installed && !has, Program: programOf(from.About.MadeBy, x.Services...),
			Needs: append([]string{}, x.Needs...), Services: append([]string{}, x.Services...), Memory: all.MemoryOf(x.Services...), Data: all.OwnData(x.Services),
			Download: from.Fetches(all, append(slices.Clone(always), x.Services...)...) - from.Fetches(all, always...),
		})
	}
	return out
}

// pagesOf is empty for an app with one page. The main one is last, since it is needed least.
func pagesOf(app string, p spec.Plan, from shelf.App, up func(service string) bool) []ServerAppPage {
	out := []ServerAppPage{}
	if p.Web == nil || len(p.Pages) == 0 {
		return out
	}
	for _, x := range p.Pages {
		out = append(out, ServerAppPage{x.Service, x.Title, programOf(from.About.MadeBy, x.Service), OpenPath(app, x.Service), up(x.Service)})
	}
	main := p.Web.Service
	return append(out, ServerAppPage{main, p.Web.Title, programOf(from.About.MadeBy, main), OpenPath(app, ""), up(main)})
}

func wellIn(services []ServerAppService) func(string) bool {
	return func(name string) bool {
		return slices.ContainsFunc(services, func(s ServerAppService) bool { return s.Name == name && s.State == run.Healthy })
	}
}

// goesWith leaves out what no source has.
func (m *Manager) goesWith(ctx context.Context, from shelf.App) ([]ServerAppGoesWith, error) {
	out := []ServerAppGoesWith{}
	for _, id := range slices.Sorted(maps.Keys(from.GoesWith)) {
		k, ok := m.packOf(ctx, id)
		if !ok {
			continue
		}
		here, _, err := m.here(ctx, id)
		if err != nil {
			return out, err
		}
		out = append(out, ServerAppGoesWith{Pack: k.Pack, Title: k.App.Title, IconPath: m.iconPath(ctx, id), Text: from.GoesWith[id], Here: here})
	}
	return out, nil
}

// packOfFile is the app of the pack these files are of, the zero one when they are of none.
func (m *Manager) packOfFile(ctx context.Context, app string, f ServerAppFiles) shelf.App {
	k, ok := m.packOf(ctx, app)
	if !ok {
		return shelf.App{}
	}
	if mark, _ := m.mark(ctx, k, f); mark == "" {
		return shelf.App{}
	}
	return k.App
}
