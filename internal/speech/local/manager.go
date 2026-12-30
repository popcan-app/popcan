package local

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/bell"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
)

var spareRoom int64 = 300 << 20

const (
	english = "en"

	hearMemory  = 110 << 20
	speakMemory = 640 << 20
)

type Options struct {
	Q *db.Queries
	// Dir is where models, voices and sockets lie; nothing else is there.
	Dir string
	// Programs is nil where this server cannot run containers.
	Programs Programs
	Releases Releases
	Client   *http.Client
	// Fixed says that the owner wants no new versions by themselves.
	Fixed func(context.Context) bool
	// Retry is how long to wait before try n after a cut connection, the first being 1.
	Retry func(n int) time.Duration
	// GiveUp is how long nothing may arrive before a job fails.
	GiveUp time.Duration
	Now    func() time.Time
	Log    *slog.Logger
}

type own struct {
	code       string
	understood bool
	voice      string
}

type task struct {
	Job
	choices []Choice
	cancel  context.CancelFunc
	stopped bool
	image   string
	// brings are the models that were not here when it began.
	brings []string
}

func (t *task) open() bool { return t.Status == Waiting || t.Status == Running }

// Manager keeps what the owner has of local speech and brings what is missing.
type Manager struct {
	o    Options
	d    folders
	x    fetcher
	bell bell.Bell
	wake chan struct{}
	// moving is held while files of models come into or go out of the set in use.
	moving sync.Mutex

	mu      sync.Mutex
	image   string
	ours    *List
	list    *List
	newest  struct{ version, image string }
	checked int64
	owned   []own
	terms   map[string]bool
	tasks   []*task
	hears   []string
	speaks  map[string]string
	// browser is what the version in use brings for a browser, or nothing.
	browser *browser
}

var (
	_ Service   = (*Manager)(nil)
	_ Installed = (*Manager)(nil)
)

// Sockets are the folders of the sockets below Dir: of the program in use and of one on trial.
func Sockets(dir string) (used, trial string) {
	return filepath.Join(dir, dirSockets), filepath.Join(dir, dirTrial)
}

func retryAfter(n int) time.Duration {
	waits := []time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute}
	return waits[min(n, len(waits))-1]
}

// Open reads what the owner has. Run brings what is missing of it and does the jobs.
func Open(ctx context.Context, o Options) (*Manager, error) {
	o.Now, o.Retry, o.GiveUp = cmpFunc(o.Now, time.Now), cmpRetry(o.Retry), cmp.Or(o.GiveUp, time.Hour)
	if o.Client == nil {
		o.Client = NewClient()
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Fixed == nil {
		o.Fixed = func(context.Context) bool { return false }
	}
	ours, err := shippedList()
	if err != nil {
		return nil, err
	}
	d := folders{o.Dir}
	if err := d.make(); err != nil {
		return nil, err
	}
	m := &Manager{o: o, d: d, x: fetcher{client: o.Client, d: d}, wake: make(chan struct{}, 1), ours: ours, list: ours, terms: map[string]bool{}}
	p, err := o.Q.SpeechProgram(ctx)
	if err != nil {
		return nil, err
	}
	m.newest.version, m.newest.image, m.checked = p.NewestVersion, p.NewestImage, p.CheckedAt
	if p.Image != "" {
		// A list this version cannot read is replaced with the one it brings, and so is the program.
		if l, err := ParseList(p.List); err == nil {
			m.image, m.list = p.Image, l
			m.browser = d.readBrowser(l)
		} else {
			o.Log.Warn("the list of local speech cannot be read", "err", err)
		}
	}
	rows, err := o.Q.SpeechLanguages(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		m.owned = append(m.owned, own{r.Code, r.Understood != 0, r.Voice})
	}
	terms, err := o.Q.SpeechTerms(ctx)
	if err != nil {
		return nil, err
	}
	for _, t := range terms {
		m.terms[t] = true
	}
	jobs, err := o.Q.SpeechJobs(ctx)
	if err != nil {
		return nil, err
	}
	for _, j := range jobs {
		t := &task{}
		if json.Unmarshal([]byte(j.Job), &t.Job) != nil || json.Unmarshal([]byte(j.Choices), &t.choices) != nil {
			continue
		}
		if t.open() {
			t.Status, t.Step, t.NextTry = Waiting, "", 0
		}
		m.tasks = append(m.tasks, t)
	}
	m.refresh()
	return m, nil
}

func cmpFunc(f, or func() time.Time) func() time.Time {
	if f == nil {
		return or
	}
	return f
}

func cmpRetry(f func(int) time.Duration) func(int) time.Duration {
	if f == nil {
		return retryAfter
	}
	return f
}

// refresh works out what can be heard and spoken now; m.mu is held or nobody else knows m yet.
func (m *Manager) refresh() {
	m.hears, m.speaks = nil, map[string]string{}
	if m.image == "" {
		return
	}
	for _, w := range m.owned {
		g := m.list.languages[w.code]
		if g == nil {
			continue
		}
		if w.understood && m.heard(g) != nil {
			m.hears = append(m.hears, w.code)
		}
		if v := g.voice(w.voice); v != nil && m.d.hasModel(m.list.models[v.Model]) {
			m.speaks[w.code] = v.ID
		}
	}
}

// heard is the model on the disk that understands g, with those every language needs.
func (m *Manager) heard(g *listLanguage) *model {
	if !g.hears() || slices.ContainsFunc(m.list.Always, func(n string) bool { return !m.d.hasModel(m.list.models[n]) }) {
		return nil
	}
	for _, n := range g.Understood.Models {
		if at := m.list.models[n]; m.d.hasModel(at) {
			return at
		}
	}
	return nil
}

func (m *Manager) Understood() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.hears)
}

func (m *Manager) Voices() map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]string, len(m.speaks))
	maps.Copy(out, m.speaks)
	return out
}

// Images are those that must not be cleaned away.
func (m *Manager) Images() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	if m.image != "" {
		out = append(out, m.image)
	}
	for _, t := range m.tasks {
		if t.open() && t.image != "" {
			out = append(out, t.image)
		}
	}
	return out
}

func (m *Manager) Events(w http.ResponseWriter, r *http.Request) { m.bell.Serve(w, r, "", bell.Life) }

func (m *Manager) Close() { m.bell.Close() }

func (m *Manager) have(code string) *own {
	i := slices.IndexFunc(m.owned, func(w own) bool { return w.code == code })
	if i < 0 {
		return nil
	}
	return &m.owned[i]
}

func (m *Manager) language(g *listLanguage) Language {
	out := Language{Code: g.Code, Name: g.Name, Native: g.Native, Understood: g.hears(), Spoken: len(g.Voices) > 0}
	if w := m.have(g.Code); w != nil {
		out.Own = &Own{Understood: w.understood}
		if v := g.voice(w.voice); v != nil {
			out.Own.Voice, out.Own.VoiceName = v.ID, v.Name
		}
	}
	return out
}

func (m *Manager) Languages(context.Context) (Languages, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := Languages{Languages: make([]Language, 0, len(m.list.Languages)), Jobs: []Job{}}
	for i := range m.list.Languages {
		g := m.language(&m.list.Languages[i])
		if g.Understood {
			out.Understood++
		}
		if g.Spoken {
			out.Spoken++
		}
		out.Languages = append(out.Languages, g)
	}
	slices.SortStableFunc(out.Languages, func(a, b Language) int { return strings.Compare(a.Name, b.Name) })
	for i := range m.list.Models {
		if at := &m.list.Models[i]; m.d.hasModel(at) {
			out.Disk += at.disk()
		}
	}
	for _, t := range m.tasks {
		if t.open() {
			out.Jobs = append(out.Jobs, t.Job)
		}
	}
	return out, nil
}

func (m *model) disk() (n int64) {
	for _, f := range m.Files {
		n += f.Bytes
	}
	return n
}

// missing is what still has to arrive for models, and what it takes on the disk; a file two of them share counts once.
func (m *Manager) missing(models []*model) (arrives, disk int64) {
	seen := map[string]bool{}
	for _, at := range models {
		for _, f := range at.Files {
			if seen[f.SHA256] || m.d.has(f) {
				continue
			}
			seen[f.SHA256] = true
			n, _ := f.arrives()
			arrives, disk = arrives+n, disk+f.Bytes
		}
	}
	return arrives, disk
}

func (m *Manager) voice(g *listLanguage, v *listVoice) Voice {
	at := m.list.models[v.Model]
	w := m.have(g.Code)
	arrives, _ := m.missing([]*model{at})
	return Voice{
		ID: v.ID, Name: v.Name, Region: v.Region, Bytes: arrives, Disk: at.disk(), Here: arrives == 0, Used: w != nil && w.voice == v.ID,
		Proposed: v.ID == g.Voices[0].ID, Author: at.Author, Licence: at.Licence, Link: at.Link, Terms: m.unread(at),
	}
}

// unread is the id of the terms of use of a model while the owner has not accepted them.
func (m *Manager) unread(at *model) string {
	if at.Terms == "" || m.terms[m.list.Terms[at.Terms].SHA256] {
		return ""
	}
	return at.Terms
}

func (m *Manager) named(l *List, names []string) []*model {
	out := make([]*model, 0, len(names))
	for _, n := range names {
		if at := l.models[n]; at != nil {
			out = append(out, at)
		}
	}
	return out
}

func (m *Manager) here(l *List) func(string) bool {
	return func(n string) bool { return m.d.hasModel(l.models[n]) }
}

func (m *Manager) detail(g *listLanguage) LanguageDetail {
	out := LanguageDetail{Language: m.language(g), Voices: make([]Voice, 0, len(g.Voices))}
	if g.hears() {
		names := m.list.hearing([]string{g.Code}, m.here(m.list))
		models := m.named(m.list, names)
		h := &Hearing{With: []string{}}
		h.Bytes, _ = m.missing(models)
		h.Here = h.Bytes == 0
		for _, at := range models {
			h.Disk += at.disk()
		}
		for _, o := range m.list.Languages {
			if o.Code != g.Code && o.hears() && slices.Contains(o.Understood.Models, names[0]) {
				h.With = append(h.With, o.Code)
			}
		}
		out.Hearing = h
	}
	for i := range g.Voices {
		out.Voices = append(out.Voices, m.voice(g, &g.Voices[i]))
	}
	for _, t := range m.tasks {
		if !slices.Contains(t.Languages, g.Code) {
			continue
		}
		if t.open() {
			j := t.Job
			out.Job = &j
			break
		}
		out.Job = nil
		if t.Status == Failed {
			j := t.Job
			out.Job = &j
		}
	}
	return out
}

func (m *Manager) Language(_ context.Context, code string) (LanguageDetail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.list.languages[code]
	if g == nil {
		return LanguageDetail{}, ErrNotFound
	}
	return m.detail(g), nil
}

type chosen struct {
	g          *listLanguage
	understand bool
	voice      *listVoice
}

// choose reads what somebody asks for against a list. Later lists may not have a voice or a language any more.
func (m *Manager) choose(l *List, choices []Choice) ([]chosen, error) {
	var out []chosen
	for _, c := range choices {
		g := l.languages[Code(c.Language)]
		if g == nil || slices.ContainsFunc(out, func(o chosen) bool { return o.g == g }) {
			return nil, ErrInvalid
		}
		x := chosen{g: g, understand: g.hears()}
		if c.Understand != nil {
			if x.understand = *c.Understand; x.understand && !g.hears() {
				return nil, ErrInvalid
			}
		}
		switch {
		case c.Voice == nil:
			if w := m.have(g.Code); w != nil {
				x.voice = g.voice(w.voice)
			}
			if x.voice == nil && len(g.Voices) > 0 {
				x.voice = &g.Voices[0]
			}
		case *c.Voice != "":
			if x.voice = g.voice(*c.Voice); x.voice == nil {
				return nil, ErrInvalid
			}
		}
		if !x.understand && x.voice == nil {
			return nil, ErrInvalid
		}
		out = append(out, x)
	}
	return out, nil
}

// models are those the owner's languages and new ones need, first to understand and then to speak.
func (m *Manager) models(l *List, more []chosen) (hearing, voices []*model) {
	var codes, names []string
	add := func(g *listLanguage, understand bool, v *listVoice) {
		if understand && g.hears() {
			codes = append(codes, g.Code)
		}
		if v != nil && !slices.Contains(names, v.Model) {
			names = append(names, v.Model)
		}
	}
	for _, w := range m.owned {
		if g := l.languages[w.code]; g != nil && !slices.ContainsFunc(more, func(c chosen) bool { return c.g == g }) {
			add(g, w.understood, g.voice(w.voice))
		}
	}
	for _, c := range more {
		add(c.g, c.understand, c.voice)
	}
	return m.named(l, l.hearing(codes, m.here(l))), m.named(l, names)
}

func (m *Manager) propose(browser []string) []Choice {
	var out []Choice
	take := func(code string) {
		if m.list.languages[code] != nil && !slices.ContainsFunc(out, func(c Choice) bool { return c.Language == code }) {
			out = append(out, Choice{Language: code})
		}
	}
	for _, tag := range browser {
		take(Code(tag))
	}
	if len(out) == 0 {
		take(english)
	}
	return out
}

// program is what is still to be downloaded for the program itself.
func (m *Manager) program(ctx context.Context) (int64, error) {
	if m.o.Programs == nil {
		return 0, ErrUnavailable
	}
	m.mu.Lock()
	image := cmp.Or(m.image, Image)
	m.mu.Unlock()
	if image == "" {
		return imageBytes, nil
	}
	p, err := m.o.Programs.Image(ctx, image)
	if err != nil {
		return 0, ErrUnavailable
	}
	if p.Here {
		return 0, nil
	}
	return imageBytes, nil
}

func (m *Manager) Plan(ctx context.Context, w Wish) (Plan, error) {
	program, err := m.program(ctx)
	if err != nil {
		program = imageBytes
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	choices := w.Choices
	if choices == nil {
		choices = m.propose(w.Browser)
	}
	picked, err := m.choose(m.list, choices)
	if err != nil {
		return Plan{}, err
	}
	return m.plan(picked, program), nil
}

func (m *Manager) plan(picked []chosen, program int64) Plan {
	out := Plan{Choices: []Planned{}, Terms: []Terms{}, Free: m.d.free()}
	if len(picked) == 0 {
		out.Fits = true
		return out
	}
	for _, c := range picked {
		p := Planned{Code: c.g.Code, Name: c.g.Name, Native: c.g.Native, Understand: c.understand}
		if c.voice != nil {
			v := m.voice(c.g, c.voice)
			p.Voice = &v
			if v.Terms != "" && !slices.ContainsFunc(out.Terms, func(t Terms) bool { return t.ID == v.Terms }) {
				t := m.list.Terms[v.Terms]
				out.Terms = append(out.Terms, Terms{ID: v.Terms, Title: t.Title, Link: t.URL})
			}
		}
		out.Choices = append(out.Choices, p)
	}
	hearing, voices := m.models(m.list, picked)
	var a, b int64
	out.Hearing, a = m.missing(hearing)
	out.Voices, b = m.missing(voices)
	out.Program = program
	out.Bytes = out.Hearing + out.Voices + program
	out.Disk = a + b + 3*program
	out.Fits = out.Bytes == 0 || out.Disk+spareRoom <= out.Free
	return out
}

func (m *Manager) Add(ctx context.Context, a Add) (Job, error) {
	program, err := m.program(ctx)
	if err != nil {
		return Job{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	picked, err := m.choose(m.list, a.Choices)
	if err != nil {
		return Job{}, err
	}
	if m.image == "" && Image == "" {
		return Job{}, ErrSource
	}
	p := m.plan(picked, program)
	for _, t := range p.Terms {
		if !slices.Contains(a.Terms, t.ID) {
			return Job{}, ErrTerms
		}
	}
	if !p.Fits {
		return Job{}, ErrSpace
	}
	for _, t := range p.Terms {
		sum := m.list.Terms[t.ID].SHA256
		if err := m.o.Q.AcceptSpeechTerms(ctx, db.AcceptSpeechTermsParams{Sha256: sum, AcceptedAt: m.o.Now().Unix()}); err != nil {
			return Job{}, err
		}
		m.terms[sum] = true
	}
	choices, codes := make([]Choice, len(picked)), make([]string, len(picked))
	for i, c := range picked {
		id := ""
		if c.voice != nil {
			id = c.voice.ID
		}
		choices[i], codes[i] = Choice{Language: c.g.Code, Understand: &c.understand, Voice: &id}, c.g.Code
	}
	return m.queue(ctx, &task{Kind: JobAdd, Languages: codes, Total: p.Bytes, choices: choices})
}

// queue is called with m.mu held.
func (m *Manager) queue(ctx context.Context, t *task) (Job, error) {
	t.ID, t.Status, t.Started = ids.New("sj_"), Waiting, m.o.Now().Unix()
	if t.Languages == nil {
		t.Languages = []string{}
	}
	if err := m.save(ctx, t); err != nil {
		return Job{}, err
	}
	m.tasks = append(m.tasks, t)
	select {
	case m.wake <- struct{}{}:
	default:
	}
	m.bell.Ring("")
	return t.Job, nil
}

func (m *Manager) save(ctx context.Context, t *task) error {
	job, err := json.Marshal(t.Job)
	if err != nil {
		return err
	}
	if t.choices == nil {
		t.choices = []Choice{}
	}
	choices, err := json.Marshal(t.choices)
	if err != nil {
		return err
	}
	open := int64(0)
	if t.open() {
		open = 1
	}
	return m.o.Q.PutSpeechJob(ctx, db.PutSpeechJobParams{ID: t.ID, Job: string(job), Choices: string(choices), Open: open, CreatedAt: t.Started})
}

func (m *Manager) busy(code string) bool {
	return slices.ContainsFunc(m.tasks, func(t *task) bool {
		return t.open() && (code == "" || t.Kind == JobUpdate || slices.Contains(t.Languages, code))
	})
}

// change lets nobody else move files. What a job works on is refused at once, since a trial takes its time.
func (m *Manager) change(code string) (func(), error) {
	m.mu.Lock()
	busy := m.busy(code)
	m.mu.Unlock()
	if busy {
		return nil, ErrBusy
	}
	m.moving.Lock()
	m.mu.Lock()
	return func() { m.mu.Unlock(); m.moving.Unlock() }, nil
}

func (m *Manager) Change(ctx context.Context, code string, c Change) (LanguageDetail, error) {
	done, err := m.change(code)
	if err != nil {
		return LanguageDetail{}, err
	}
	defer done()
	g := m.list.languages[code]
	if g == nil {
		return LanguageDetail{}, ErrNotFound
	}
	w := m.have(code)
	if w == nil {
		return LanguageDetail{}, ErrMissing
	}
	if m.busy(code) {
		return LanguageDetail{}, ErrBusy
	}
	next := *w
	if c.Understand != nil {
		if next.understood = *c.Understand; next.understood {
			if !g.hears() {
				return LanguageDetail{}, ErrInvalid
			}
			if m.heard(g) == nil {
				return LanguageDetail{}, ErrMissing
			}
		}
	}
	if c.Voice != nil {
		if next.voice = *c.Voice; next.voice != "" {
			v := g.voice(next.voice)
			if v == nil {
				return LanguageDetail{}, ErrInvalid
			}
			if at := m.list.models[v.Model]; !m.d.hasModel(at) || m.unread(at) != "" {
				return LanguageDetail{}, ErrMissing
			}
		}
	}
	if !next.understood && next.voice == "" {
		return LanguageDetail{}, ErrInvalid
	}
	if err := m.put(ctx, next); err != nil {
		return LanguageDetail{}, err
	}
	*w = next
	var gone []string
	if !next.understood && g.hears() {
		gone = g.Understood.Models
	}
	if err := m.settle(gone); err != nil {
		return LanguageDetail{}, err
	}
	return m.detail(g), nil
}

func (m *Manager) put(ctx context.Context, w own) error {
	understood := int64(0)
	if w.understood {
		understood = 1
	}
	return m.o.Q.PutSpeechLanguage(ctx, db.PutSpeechLanguageParams{Code: w.code, Understood: understood, Voice: w.voice, AddedAt: m.o.Now().Unix()})
}

// settle makes the set in use agree with what the owner has, and takes away those of gone that nothing needs any more.
// Both locks are held.
func (m *Manager) settle(gone []string) error {
	var more []chosen
	for _, t := range m.tasks {
		if !t.open() {
			continue
		}
		if c, err := m.choose(m.list, t.choices); err == nil {
			more = append(more, c...)
		}
	}
	hearing, voices := m.models(m.list, nil)
	err := m.show(m.list, m.owned, slices.Concat(hearing, voices))
	if len(gone) > 0 {
		later, laterVoices := m.models(m.list, more)
		keep := slices.Concat(hearing, voices, later, laterVoices)
		err = errors.Join(err, m.d.drop(m.list.Version, m.named(m.list, append(slices.Clone(m.list.Always), gone...)), keep))
	}
	m.refresh()
	if m.o.Programs != nil {
		m.o.Programs.Changed()
	}
	m.bell.Ring("")
	return err
}

// show puts models and the cards of the voices in use into the set of a list. Files that are not here yet are left out.
func (m *Manager) show(l *List, owned []own, models []*model) error {
	for _, at := range models {
		if m.d.hasModel(at) {
			if err := m.d.link(l.Version, at); err != nil {
				return err
			}
		}
	}
	var cards []*listVoice
	for _, w := range owned {
		if g := l.languages[w.code]; g != nil {
			if v := g.voice(w.voice); v != nil && m.d.hasModel(l.models[v.Model]) {
				cards = append(cards, v)
			}
		}
	}
	return m.d.cards(l.Version, cards)
}

func (m *Manager) RemoveLanguage(ctx context.Context, code string) error {
	done, err := m.change(code)
	if err != nil {
		return err
	}
	defer done()
	g := m.list.languages[code]
	if g == nil || m.have(code) == nil {
		return ErrNotFound
	}
	if m.busy(code) {
		return ErrBusy
	}
	if err := m.o.Q.DropSpeechLanguage(ctx, code); err != nil {
		return err
	}
	m.owned = slices.DeleteFunc(m.owned, func(w own) bool { return w.code == code })
	return m.settle(modelsOf(g))
}

func modelsOf(g *listLanguage) (out []string) {
	if g.hears() {
		out = slices.Clone(g.Understood.Models)
	}
	for _, v := range g.Voices {
		if !slices.Contains(out, v.Model) {
			out = append(out, v.Model)
		}
	}
	return out
}

func (m *Manager) RemoveVoice(_ context.Context, id string) error {
	m.mu.Lock()
	g, _ := m.list.findVoice(id)
	m.mu.Unlock()
	if g == nil {
		return ErrNotFound
	}
	done, err := m.change(g.Code)
	if err != nil {
		return err
	}
	defer done()
	_, v := m.list.findVoice(id)
	if v == nil || !m.d.hasModel(m.list.models[v.Model]) {
		return ErrNotFound
	}
	for _, w := range m.owned {
		if o := m.list.languages[w.code]; o != nil {
			// Voices that share their files go together.
			if used := o.voice(w.voice); used != nil && used.Model == v.Model {
				return ErrUsed
			}
		}
	}
	if m.busy(g.Code) {
		return ErrBusy
	}
	return m.settle([]string{v.Model})
}

func (m *Manager) Sample(ctx context.Context, id string) (Sample, error) {
	m.mu.Lock()
	_, v := m.list.findVoice(id)
	base := m.list.Samples
	m.mu.Unlock()
	if v == nil {
		return Sample{}, ErrNotFound
	}
	b, err := m.x.small(ctx, base+v.Sample.File, v.Sample.Bytes, v.Sample.SHA256)
	return Sample{Type: "audio/ogg", Data: b}, err
}

func (m *Manager) Terms(ctx context.Context, id string) (TermsText, error) {
	m.mu.Lock()
	t, ok := m.list.Terms[id]
	m.mu.Unlock()
	if !ok {
		return TermsText{}, ErrNotFound
	}
	b, err := m.x.small(ctx, t.URL, t.Bytes, t.SHA256)
	return TermsText{ID: id, Title: t.Title, Link: t.URL, Text: strings.ToValidUTF8(string(b), "")}, err
}

func (m *Manager) Job(_ context.Context, id string) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.task(id); t != nil {
		return t.Job, nil
	}
	return Job{}, ErrNotFound
}

func (m *Manager) task(id string) *task {
	i := slices.IndexFunc(m.tasks, func(t *task) bool { return t.ID == id })
	if i < 0 {
		return nil
	}
	return m.tasks[i]
}

// Newer compares two versions such as 1.2.3.
func Newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	return slices.CompareFunc(x, y, func(p, q string) int {
		i, _ := strconv.Atoi(p)
		j, _ := strconv.Atoi(q)
		return cmp.Compare(i, j)
	}) > 0
}

func (m *Manager) Components(ctx context.Context) (Components, error) {
	out := Components{State: "none", Parts: []Part{}, Credits: []Credit{}}
	var p Program
	var err error
	m.mu.Lock()
	image := m.image
	m.mu.Unlock()
	if m.o.Programs == nil {
		out.State = "unavailable"
	} else if image != "" {
		if p, err = m.o.Programs.Image(ctx, image); err != nil {
			out.State = "unavailable"
		} else if p.Here {
			out.State = "ready"
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out.Newest, out.CheckedAt, out.Program = m.newest.version, m.checked, p.Bytes
	if m.image != "" {
		out.Version = m.list.Version
		out.Newer = m.newest.version != "" && Newer(m.newest.version, m.list.Version)
	}
	for _, t := range m.tasks {
		if t.Kind == JobUpdate {
			out.Update = nil
			if t.Status != Done && t.Status != Stopped {
				j := t.Job
				out.Update = &j
			}
		}
	}
	hear, speak := Part{ID: "hear", Languages: []string{}, Memory: hearMemory}, Part{ID: "speak", Languages: []string{}, Memory: speakMemory}
	names := map[string][]string{}
	for _, w := range m.owned {
		if w.understood {
			hear.Languages = append(hear.Languages, w.code)
		}
		if g := m.list.languages[w.code]; g != nil && w.voice != "" {
			speak.Languages = append(speak.Languages, w.code)
			if v := g.voice(w.voice); v != nil && !slices.Contains(names[v.Model], v.Name) {
				names[v.Model] = append(names[v.Model], v.Name)
			}
		}
	}
	for i := range m.list.Models {
		at := &m.list.Models[i]
		if !m.d.hasModel(at) {
			continue
		}
		if at.Kind == "voice" {
			speak.Disk += at.disk()
		} else {
			hear.Disk += at.disk()
		}
		j := slices.IndexFunc(out.Credits, func(c Credit) bool { return c.Author == at.Author && c.Licence == at.Licence && c.Link == at.Link })
		if j < 0 {
			j = len(out.Credits)
			out.Credits = append(out.Credits, Credit{Author: at.Author, Licence: at.Licence, Link: at.Link})
		}
		out.Credits[j].Voices = append(out.Credits[j].Voices, names[at.Name]...)
	}
	out.Parts = append(out.Parts, hear, speak)
	return out, nil
}

// Look asks which version is the newest.
func (m *Manager) Look(ctx context.Context) (Components, error) {
	if m.o.Releases == nil {
		return Components{}, ErrSource
	}
	version, image, err := m.o.Releases.Newest(ctx)
	if err != nil || !listVersion.MatchString(version) || image == "" {
		return Components{}, ErrSource
	}
	now := m.o.Now().Unix()
	if err := m.o.Q.KnowSpeechProgram(ctx, db.KnowSpeechProgramParams{NewestVersion: version, NewestImage: image, CheckedAt: now}); err != nil {
		return Components{}, err
	}
	m.mu.Lock()
	m.newest.version, m.newest.image, m.checked = version, image, now
	m.mu.Unlock()
	m.bell.Ring("")
	return m.Components(ctx)
}

func (m *Manager) Update(ctx context.Context) (Job, error) {
	if m.o.Programs == nil {
		return Job{}, ErrUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.image == "" || m.newest.version == "" || !Newer(m.newest.version, m.list.Version):
		return Job{}, ErrNewest
	case slices.ContainsFunc(m.tasks, func(t *task) bool { return t.open() && t.Kind == JobUpdate }):
		return Job{}, ErrBusy
	}
	return m.queue(ctx, &task{Kind: JobUpdate, From: m.list.Version, To: m.newest.version, Total: imageBytes})
}

// Night looks for a new version and, unless the owner keeps the one that is here, begins to update to it. It says whether it did.
// A version that did not pass its trial is not tried again.
func (m *Manager) Night(ctx context.Context) (bool, error) {
	m.mu.Lock()
	image := m.image
	m.mu.Unlock()
	if image == "" || strings.HasPrefix(image, builtHere) || m.o.Fixed(ctx) {
		return false, nil
	}
	c, err := m.Look(ctx)
	if err != nil {
		return false, err
	}
	if !c.Newer || c.Update != nil && (c.Update.Status == Waiting || c.Update.Status == Running || c.Update.Status == Back && c.Update.To == c.Newest) {
		return false, nil
	}
	_, err = m.Update(ctx)
	return err == nil, err
}

func (m *Manager) Remove(ctx context.Context) error {
	if m.o.Programs == nil {
		return ErrUnavailable
	}
	done, err := m.change("")
	if err != nil {
		return err
	}
	defer done()
	if m.busy("") {
		return ErrBusy
	}
	if m.image == "" && len(m.owned) == 0 {
		return ErrNotFound
	}
	if err := m.o.Programs.Use(ctx, "", ""); err != nil {
		return ErrUnavailable
	}
	for _, w := range m.owned {
		if err := m.o.Q.DropSpeechLanguage(ctx, w.code); err != nil {
			return err
		}
	}
	if err := m.o.Q.UseSpeechProgram(ctx, db.UseSpeechProgramParams{List: []byte{}}); err != nil {
		return err
	}
	image := m.image
	m.image, m.list, m.owned, m.browser = "", m.ours, nil, nil
	m.refresh()
	m.bell.Ring("")
	m.dropImage(ctx, image)
	return m.d.tidy(&List{Version: "none"})
}

// Forget takes everything away after a reset, which has emptied the database already.
func (m *Manager) Forget(ctx context.Context) error {
	m.mu.Lock()
	for _, t := range m.tasks {
		if t.open() {
			t.stopped, t.Status = true, Stopped
			if t.cancel != nil {
				t.cancel()
			}
		}
	}
	m.tasks = nil
	m.mu.Unlock()
	m.moving.Lock()
	defer m.moving.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	image := m.image
	m.image, m.list, m.owned, m.terms, m.checked = "", m.ours, nil, map[string]bool{}, 0
	m.newest.version, m.newest.image, m.browser = "", "", nil
	m.refresh()
	m.bell.Ring("")
	if m.o.Programs != nil {
		if err := m.o.Programs.Use(ctx, "", ""); err != nil {
			m.o.Log.Warn("the program of local speech was not stopped", "err", err)
		}
		m.dropImage(ctx, image)
	}
	return errors.Join(m.d.strays(), m.d.tidy(&List{Version: "none"}), m.d.cards(m.list.Version, nil))
}
