package packs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/takes"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	theSource = "src_friends"
	thePack   = "tool"
	theDir    = "workflows/tool/"
)

// world is everything a pack meets here. The code of its packs is made of words: "can <kind> <what>" is something it can do,
// "setting <name>" and "needs <name>" are settings, "ran <text>" is a migration, "wants <x>" a test that passes when another
// file "has <x>", "vogel <x>" a test of the last file that passes when x has that name, and a take replays while its return stands in the code.
type world struct {
	t testing.TB
	*Service
	mu sync.Mutex

	packs     map[string]packfile.Pack
	listed    []sources.Listed
	taken     map[string][]packfile.Withdrawal
	sourceOff bool
	looks     int
	phoned    int
	asked     int
	onLook    func()

	main     map[string]string
	bases    map[string]map[string]string
	values   map[string]map[string]any
	paused   map[string]string
	deleted  []string
	landings []skills.PackLanding
	noLand   error

	app       AppHere
	store     AppHere
	noInstall error

	ready    bool
	runs     []string
	noFirst  error
	filled   map[string]bool
	server   map[string]string
	misfit   bool
	jobs     []string
	noServer error

	chats []Joining
	draft map[string]string

	agreed int
	told   []Tell
	hold   chan struct{}
}

func ownerCtx(t testing.TB) context.Context {
	return api.WithPrincipal(t.Context(), auth.Principal{Kind: "owner"})
}

func newWorld(t testing.TB) *world {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	w := &world{
		t: t, packs: map[string]packfile.Pack{}, taken: map[string][]packfile.Withdrawal{}, main: map[string]string{}, bases: map[string]map[string]string{},
		values: map[string]map[string]any{}, paused: map[string]string{}, filled: map[string]bool{}, server: map[string]string{}, agreed: NoticeVersion, ready: true,
	}
	w.Service = w.service(st)
	t.Cleanup(func() {
		_ = w.Close()
		_ = st.Close()
	})
	return w
}

func (w *world) service(st *store.Store) *Service {
	return New(Options{
		Store: st, From: from{w}, Code: fakeCode{w}, Workspace: files{w}, Declares: files{w}, Phone: phone{w}, Runs: functions{w}, Server: server{w}, Chats: chats{w},
		Filled:  func(_ context.Context, slot string) bool { return locked(w, func() bool { return w.filled[slot] }) },
		Agreed:  func(context.Context) int { return w.agreed },
		Agree:   func(_ context.Context, v int) error { w.agreed = v; return nil },
		Tell:    func(_ context.Context, t Tell) { locked(w, func() any { w.told = append(w.told, t); return nil }) },
		Version: "1.4.0", Processor: "amd64", Now: func() time.Time { return time.Unix(1_800_000_000, 0) },
	})
}

func (w *world) restart() {
	w.t.Helper()
	if err := w.Close(); err != nil {
		w.t.Fatal(err)
	}
	w.Service = w.service(w.o.Store)
	w.Resume(w.t.Context())
}

func locked[T any](w *world, f func() T) T {
	w.mu.Lock()
	defer w.mu.Unlock()
	return f()
}

// offers puts a version of a pack into the source.
func (w *world) offers(version int, files map[string]string, change ...func(h *packfile.Header)) packfile.Pack {
	h := packfile.Header{ID: thePack, Format: 1, Version: version, Name: "Tool", Text: "Does things.", Popcan: "1.0.0", Authors: []packfile.Author{{GitHub: "ada", Name: "Ada"}}}
	for _, f := range change {
		f(&h)
	}
	p := packfile.Pack{Header: h, Files: map[string][]byte{}}
	header, err := packfile.Write(h)
	if err != nil {
		w.t.Fatal(err)
	}
	in := map[string][]byte{}
	for at, text := range files {
		if folderOf(at) == "" || strings.HasPrefix(at, "takes/") {
			p.Files[at] = []byte(text)
		} else {
			in[at] = []byte(text)
		}
	}
	packed, err := packfile.Packed(h.ID, in)
	if err != nil {
		w.t.Fatal(err)
	}
	maps.Copy(p.Files, packed)
	p.Files[packfile.File] = header
	p.Digest = packfile.Digest(p.Files)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.packs[theSource+"/"+h.ID] = p
	w.listed = slices.DeleteFunc(w.listed, func(l sources.Listed) bool { return l.Source == theSource && l.Header.ID == h.ID })
	w.listed = append(w.listed, sources.Listed{Source: theSource, Header: h, Digest: p.Digest, SeenAt: 1_799_000_000})
	return p
}

func take(returns string) string {
	b, _ := json.Marshal(takes.Take{Format: 1, Ref: "tool#run", On: "2026-12-30", Params: json.RawMessage(`{}`), Calls: []takes.Call{}, Returns: json.RawMessage(`"` + returns + `"`)})
	return string(b)
}

func (w *world) get(choices ...string) View {
	w.t.Helper()
	v, err := w.Get(ownerCtx(w.t), theSource, thePack, chosen(choices))
	if err != nil {
		w.t.Fatal(err)
	}
	return v
}

func chosen(pairs []string) map[string]string {
	out := map[string]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		out[pairs[i]] = pairs[i+1]
	}
	return out
}

func yes(v View, choices ...string) Yes {
	return Yes{Digest: v.Digest, CardHash: v.CardHash, Choices: chosen(choices)}
}

// rests waits until nobody works on the pack.
func (w *world) rests() View {
	w.t.Helper()
	w.ends()
	return w.get()
}

func (w *world) ends() {
	w.t.Helper()
	w.Service.mu.Lock()
	r := w.Service.runs[thePack]
	w.Service.mu.Unlock()
	if r != nil {
		select {
		case <-r.done:
		case <-time.After(10 * time.Second):
			w.t.Fatal("the work does not end")
		}
	}
}

func (w *world) added(files map[string]string, change ...func(h *packfile.Header)) View {
	w.t.Helper()
	w.offers(1, files, change...)
	if _, err := w.Add(ownerCtx(w.t), theSource, thePack, yes(w.get())); err != nil {
		w.t.Fatal(err)
	}
	v := w.rests()
	if v.State != Added || v.Installed != 1 {
		w.t.Fatalf("not added: %+v", v)
	}
	return v
}

func (w *world) updates(choices ...string) View {
	w.t.Helper()
	if _, err := w.Update(ownerCtx(w.t), theSource, thePack, yes(w.get(choices...), choices...)); err != nil {
		w.t.Fatal(err)
	}
	v := w.rests()
	if v.State != Added || v.Waiting != 0 {
		w.t.Fatalf("not updated: %+v", v)
	}
	return v
}

func (w *world) refuses(want error, choices ...string) {
	w.t.Helper()
	before := locked(w, func() int { return len(w.landings) })
	if _, err := w.Update(ownerCtx(w.t), theSource, thePack, yes(w.get(choices...), choices...)); !errors.Is(err, want) {
		w.t.Fatalf("got %v, want %v", err, want)
	}
	if n := locked(w, func() int { return len(w.landings) }); n != before {
		w.t.Fatal("something landed")
	}
}

func (w *world) edits(p, text string) { locked(w, func() any { w.main[p] = text; return nil }) }
func (w *world) drops(p string)       { locked(w, func() any { delete(w.main, p); return nil }) }

func (w *world) has(p, want string) {
	w.t.Helper()
	got, ok := w.main[p]
	if want == "" && ok || want != "" && got != want {
		w.t.Errorf("%s is %q, want %q", p, got, want)
	}
}

func change(v View, p string) Change {
	for _, c := range v.Changes {
		if c.Path == p {
			return c
		}
	}
	return Change{}
}

func (w *world) conflict(p, why string, offers ...string) {
	w.t.Helper()
	if c := change(w.get(), p); !c.Conflict || c.Why != why || !slices.Equal(c.Offers, offers) {
		w.t.Fatalf("%s: %+v, want %s %v", p, c, why, offers)
	}
}

func noted(v View, code string) *Note {
	for _, n := range v.Notes {
		if n.Code == code {
			return &n
		}
	}
	return nil
}

type from struct{ w *world }

func (f from) List(context.Context) ([]sources.Source, error) {
	return []sources.Source{{ID: theSource, Name: "Friends", Commit: "c1"}, {ID: sources.Community, Name: "Community", Community: true}}, nil
}

func (f from) Packs(context.Context) ([]sources.Listed, error) {
	return locked(f.w, func() []sources.Listed {
		if f.w.sourceOff {
			return nil
		}
		return slices.Clone(f.w.listed)
	}), nil
}

func (f from) Pack(_ context.Context, source, id string) (packfile.Pack, error) {
	f.w.mu.Lock()
	defer f.w.mu.Unlock()
	f.w.asked++
	p, ok := f.w.packs[source+"/"+id]
	if !ok || f.w.sourceOff {
		return packfile.Pack{}, sources.ErrNotFound
	}
	return p, nil
}

func (f from) Withdrawn(_ context.Context, source string) ([]packfile.Withdrawal, error) {
	return locked(f.w, func() []packfile.Withdrawal { return f.w.taken[source] }), nil
}

func (f from) Look(context.Context, string) (sources.Source, error) {
	f.w.looks++
	if f.w.onLook != nil {
		f.w.onLook()
	}
	return sources.Source{}, nil
}

type fakeCode struct{ w *world }

func words(files map[string]string, first string) []string {
	var out []string
	for _, p := range slices.Sorted(maps.Keys(files)) {
		for l := range strings.Lines(files[p]) {
			if rest, ok := strings.CutPrefix(strings.TrimSpace(l), first+" "); ok {
				out = append(out, rest)
			}
		}
	}
	return out
}

func (c fakeCode) Can(_ context.Context, files map[string]string) (skills.Can, []skills.CodeProblem, error) {
	can := skills.Can{Functions: []string{}}
	for _, x := range words(files, "can") {
		kind, what, _ := strings.Cut(x, " ")
		can.Lines = append(can.Lines, skills.CanLine{Kind: kind, What: what})
	}
	can.Hash = sum(fmt.Sprint(can.Lines))
	if len(words(files, "broken")) > 0 {
		return can, []skills.CodeProblem{{File: "index.ts", Line: 1, Severity: "error", Message: "broken"}}, nil
	}
	return can, nil, nil
}

func (c fakeCode) CheckProblems(_ context.Context, files scripthost.Files) (skills.Meta, []scripthost.FnSpec, []skills.CodeProblem, error) {
	var m skills.Meta
	for p := range files {
		if ran := words(map[string]string{p: files[p]}, "ran"); len(ran) > 0 {
			m.Databases = append(m.Databases, scripthost.Database{File: p, Migrations: ran})
		}
	}
	return m, nil, nil, nil
}

func (c fakeCode) TestFiles(_ context.Context, _ string, files scripthost.Files) skills.TestRun {
	var out skills.TestRun
	has := words(files, "has")
	for _, x := range words(files, "wants") {
		out.Results = append(out.Results, scripthost.TestOutcome{Name: "wants " + x, OK: slices.Contains(has, x), Error: "it is not there"})
	}
	for _, x := range words(files, "vogel") {
		out.Results = append(out.Results, scripthost.TestOutcome{Name: slices.Sorted(maps.Keys(files))[len(files)-1] + " › a letter", OK: strings.Contains(x, "Vogel")})
	}
	return out
}

func (c fakeCode) PlayTake(_ context.Context, files scripthost.Files, t takes.Take, _ takes.Mode) (takes.Result, takes.Take) {
	want := strings.Trim(string(t.Returns), `"`)
	ok := slices.ContainsFunc(slices.Collect(maps.Values(files)), func(s string) bool { return strings.Contains(s, want) })
	res := takes.Result{OK: ok}
	if !ok {
		res.Diverged = "it returns something else"
	}
	return res, t
}

func (c fakeCode) LandPack(ctx context.Context, by skills.Caller, l skills.PackLanding) (skills.PackLanded, error) {
	if by.Kind != "owner" {
		return skills.PackLanded{}, errors.New("not the owner")
	}
	can, _, _ := c.Can(ctx, l.Files)
	c.w.mu.Lock()
	defer c.w.mu.Unlock()
	if c.w.noLand != nil {
		return skills.PackLanded{}, c.w.noLand
	}
	if can.Hash != l.CanHash {
		return skills.PackLanded{}, errors.New("not the card")
	}
	for p := range l.Files {
		if ofServer(p) {
			return skills.PackLanded{}, errors.New("a file of a server app")
		}
	}
	maps.Copy(c.w.main, l.Files)
	for _, p := range l.Delete {
		delete(c.w.main, p)
	}
	c.w.landings = append(c.w.landings, l)
	return skills.PackLanded{Commit: "c"}, nil
}

func (c fakeCode) PackBase(_ context.Context, pack string) (map[string]string, error) {
	return locked(c.w, func() map[string]string { return maps.Clone(c.w.bases[pack]) }), nil
}

func (c fakeCode) SetPackBase(_ context.Context, pack string, files map[string]string) error {
	locked(c.w, func() any { c.w.bases[pack] = maps.Clone(files); return nil })
	return nil
}

func (c fakeCode) PausePack(_ context.Context, slugs []string, why string) error {
	c.w.mu.Lock()
	defer c.w.mu.Unlock()
	for _, s := range slugs {
		if c.w.paused[s] = why; why == "" {
			delete(c.w.paused, s)
		}
	}
	return nil
}

func (c fakeCode) Settings(context.Context, string) ([]skills.SkillSetting, error) { return nil, nil }

func (c fakeCode) SetSettings(_ context.Context, slug string, values map[string]any) error {
	locked(c.w, func() any { c.w.values[slug] = values; return nil })
	return nil
}

func (c fakeCode) Delete(_ context.Context, slug, _ string) error {
	locked(c.w, func() any { c.w.deleted = append(c.w.deleted, slug); return nil })
	return nil
}

type files struct{ w *world }

func (f files) Files(_ context.Context, dirs []string) (map[string]string, error) {
	f.w.mu.Lock()
	defer f.w.mu.Unlock()
	out := map[string]string{}
	for p, text := range f.w.main {
		if slices.Contains(dirs, folderOf(p)) {
			out[p] = text
		}
	}
	return out, nil
}

func (f files) Declared(_ context.Context, all map[string]string) (map[string][]skills.SkillSetting, error) {
	f.w.mu.Lock()
	defer f.w.mu.Unlock()
	out := map[string][]skills.SkillSetting{}
	for _, m := range modules(all) {
		for _, first := range []string{"setting", "needs"} {
			for _, name := range words(m.files, first) {
				x := skills.SkillSetting{Name: name, Kind: "text", Needed: first == "needs", Value: ""}
				if v, ok := f.w.values[m.Slug][name]; ok {
					x.Value = v
				}
				out[m.Slug] = append(out[m.Slug], x)
			}
		}
	}
	return out, nil
}

type phone struct{ w *world }

func (p phone) App(context.Context, string) (AppHere, error) {
	return locked(p.w, func() AppHere { p.w.phoned++; return p.w.app }), nil
}

func (p phone) Install(ctx context.Context, _, _ string) error {
	if p.w.hold != nil {
		select {
		case <-p.w.hold:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return locked(p.w, func() error {
		if p.w.noInstall == nil {
			p.w.app = p.w.store
		}
		return p.w.noInstall
	})
}

type functions struct{ w *world }

func (f functions) Ready(_ context.Context, ref string) (bool, error) {
	f.w.runs = append(f.w.runs, ref)
	return f.w.ready, nil
}

func (f functions) First(_ context.Context, ref string) error {
	f.w.runs = append(f.w.runs, ref)
	return f.w.noFirst
}

type server struct{ w *world }

func (s server) Has(_ context.Context, app string) (bool, error) {
	return locked(s.w, func() bool { return s.w.server[app] != "" }), nil
}

func (s server) Look(_ context.Context, _ string, f serverapps.PackFiles) (ServerLook, error) {
	out := ServerLook{Misfit: s.w.misfit}
	for _, x := range words(map[string]string{"": f.Compose}, "# wish") {
		out.Wishes = append(out.Wishes, spec.Wish{Code: "internet", Subject: x})
	}
	return out, nil
}

func (s server) to(app, did string, f serverapps.PackFiles) error {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	s.w.jobs = append(s.w.jobs, did)
	if s.w.noServer != nil {
		return s.w.noServer
	}
	s.w.server[app] = f.Compose
	s.w.main[workspace.Server+"/"+app+"/"+workspace.ComposeFile] = f.Compose
	for name, b := range f.Own {
		s.w.main[workspace.Server+"/"+app+"/"+workspace.ServerOwn+"/"+name] = string(b)
	}
	return nil
}

func (s server) Install(ctx context.Context, app string) error {
	text, ok := s.w.Merged(ctx, app)
	if !ok {
		return errors.New("no file")
	}
	return s.to(app, "install", text)
}

func (s server) Update(ctx context.Context, app string) error {
	text, ok := s.w.Merged(ctx, app)
	if !ok {
		return errors.New("no file")
	}
	if err := s.to(app, "update", text); err != nil {
		return err
	}
	return s.w.Updated(ctx, app, 2)
}

func (s server) Back(ctx context.Context, app string) error {
	text, _ := s.w.Merged(ctx, app)
	return s.to(app, "back", text)
}

func (s server) Remove(_ context.Context, app string, data bool) error {
	locked(s.w, func() any {
		s.w.jobs = append(s.w.jobs, fmt.Sprintf("remove %t", data))
		delete(s.w.server, app)
		return nil
	})
	return nil
}

type chats struct{ w *world }

func (c chats) Begin(_ context.Context, j Joining) (string, error) {
	c.w.chats = append(c.w.chats, j)
	c.w.draft = maps.Clone(j.Files)
	return "chat_1", nil
}

func (c chats) Draft(context.Context, string, []string) (map[string]string, error) {
	return maps.Clone(c.w.draft), nil
}
