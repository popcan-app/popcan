package sources_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/sources"
	"github.com/popcan-app/popcan/internal/sqlview"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

const weather = `import { defineWidget, source, useSource, Face, Figure, Picture } from "popcan/widgets"

export const meta = { name: "Weather now", hosts: ["api.open-meteo.com"] }

export const forecast = source({ every: "30m" }, async ({ config }) => {
  const url = ` + "`" + `https://api.open-meteo.com/v1/forecast?latitude=${config.lat}&longitude=${config.lon}&current=temperature_2m,weather_code&hourly=temperature_2m&forecast_hours=12` + "`" + `
  const r = await fetch(url).then((x) => x.json())
  return { temp: Math.round(r.current.temperature_2m), code: r.current.weather_code, hours: r.hourly.temperature_2m }
})

const sceneOf = (c: number) => (c >= 95 ? "storm" : c >= 61 ? "rain" : c >= 45 ? "fog" : c >= 1 ? "cloud" : "sun")

export default defineWidget({
  title: "Weather now",
  sizes: ["s", "m"],
  config: { lat: 52.52, lon: 13.41 },
  render({ size }) {
    const { data, stale } = useSource(forecast)
    if (!data) return <Face layout="scene" big="-" label="Weather" picture={<Picture kind="scene" scene="cloud" />} />
    return (
      <Face layout={size === "s" ? "scene" : "split"} big={` + "`" + `${data.temp}°` + "`" + `} label="Now" note={stale ? "updated earlier" : undefined}
        picture={size === "s" ? <Picture kind="scene" scene={sceneOf(data.code)} /> : <Figure kind="curve" label="Next 12 hours" values={data.hours} />} />
    )
  },
})
`

const scan = `import { defineDatabase, defineWidget, definePage, action, useRows, openPage, Face, Button, Heading, Capture } from "popcan/widgets"

export const meta = { name: "Documents" }

export const db = defineDatabase([` + "`" + `create table docs (id integer primary key, asset text not null, code text, at integer not null)` + "`" + `])

export const save = action({ mutates: true }, async ({ db }, { asset, code }) => {
  db.run("insert into docs (asset, code, at) values (?, ?, ?)", [asset, code?.value ?? null, Date.now()])
})

export const scan = definePage({
  name: "scan",
  params: { mode: ["document", "qr"] },
  render({ params }) {
    return (
      <>
        <Heading>{params.mode === "qr" ? "Scan a code" : "Scan a document"}</Heading>
        <Capture mode={params.mode ?? "document"} onResult={save} />
      </>
    )
  },
})

export default defineWidget({
  title: "Documents",
  sizes: ["s"],
  render() {
    const [{ n }] = useRows(db, "select count(*) n from docs")
    return (
      <Face layout="plain" palette="paper" picture={{ icon: "ms:document_scanner" }} big={String(n)} label="Scanned">
        <Button label="Scan" action={openPage("scan", { mode: "document" })} />
      </Face>
    )
  },
})
`

const forecastBody = `{"current":{"temperature_2m":3.6,"weather_code":63},"hourly":{"temperature_2m":[3,4,5,4,3,2,2,1,1,0,0,1]}}`

type clockT struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clockT) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clockT) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// directRuns runs each source at once and tells the sources how it ended, as the run pool would.
type directRuns struct {
	svc  *skills.Service
	src  *sources.Service
	mu   sync.Mutex
	refs []string
	busy bool
	// timeout ends each run as one that waited too long for its place, before it is called.
	timeout bool
	// before runs before each call.
	before func()
	queued []runs.SkillRun
}

func (d *directRuns) Submit(ctx context.Context, req runs.Request) (runs.SkillRun, error) {
	d.mu.Lock()
	d.refs = append(d.refs, req.Ref)
	busy, timeout, before := d.busy, d.timeout, d.before
	id := fmt.Sprintf("run_%d", len(d.refs))
	d.mu.Unlock()
	if busy {
		return runs.SkillRun{}, runs.ErrQueueFull
	}
	r := runs.SkillRun{ID: id, Ref: req.Ref, CallerKind: req.Caller.Kind, Status: runs.StatusDone}
	if timeout {
		r.Status, r.Error = runs.StatusTimedOut, "every place for a run was taken"
		d.src.Finished(r)
		return r, nil
	}
	if before != nil {
		before()
	}
	if _, err := d.svc.Call(ctx, req.Caller, req.Ref, req.Params, skills.Hooks{RunID: id}); err != nil {
		r.Status, r.Error = runs.StatusFailed, err.Error()
	}
	d.src.Finished(r)
	return r, nil
}

func (d *directRuns) Active() (running, queued []runs.SkillRun) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return nil, slices.Clone(d.queued)
}

// spy notes which host modules each call of a function got.
type spy struct {
	scripthost.Engine
	mu      sync.Mutex
	modules map[string][]string
}

func (s *spy) Call(ctx context.Context, files scripthost.Files, entry, fn string, params json.RawMessage, mutates bool, env scripthost.Env) (json.RawMessage, error) {
	s.mu.Lock()
	for name := range env.Modules {
		if !slices.Contains(s.modules[fn], name) {
			s.modules[fn] = append(s.modules[fn], name)
		}
	}
	s.mu.Unlock()
	return s.Engine.Call(ctx, files, entry, fn, params, mutates, env)
}

func (s *spy) of(fn string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(slices.Values(s.modules[fn]))
}

type env struct {
	spy     *spy
	svc     *skills.Service
	src     *sources.Service
	runs    *directRuns
	clock   *clockT
	data    *agentdata.Store
	fetched *[]string
	fail    *error
	touched *[]string
	limit   *atomic.Int32
	offline *atomic.Bool
	repairs *atomic.Bool
	off     *atomic.Bool
	body    *atomic.Pointer[string]
	// down is the one host that answers 503.
	down *atomic.Pointer[string]
}

func newEnv(t *testing.T) env {
	t.Helper()
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	c := &clockT{t: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)}
	data := agentdata.New(t.TempDir(), c.now)
	t.Cleanup(func() { _ = data.Close() })
	var (
		mu      sync.Mutex
		fetched []string
		fail    error
		touched []string
	)
	body, offline, repairs := &atomic.Pointer[string]{}, &atomic.Bool{}, &atomic.Bool{}
	down := &atomic.Pointer[string]{}
	sp := &spy{Engine: runnertest.New(t), modules: map[string][]string{}}
	svc := skills.New(skills.MemoryRepo(c.now), st.Q, sp, skills.Deps{
		Devices: fake.New(), WebContent: fake.WebContent{}, Data: data, Widgets: widgets.New(st.Q, c.now),
		HTTPPolicy: func(context.Context) fetch.Policy { return fetch.Policy{HTTPSOnly: true} },
		Fetch: func(_ context.Context, req fetch.Request) (fetch.Response, error) {
			mu.Lock()
			defer mu.Unlock()
			fetched = append(fetched, req.URL)
			if fail != nil {
				return fetch.Response{}, fail
			}
			if h := down.Load(); h != nil && strings.Contains(req.URL, *h) {
				return fetch.Response{Status: 503, URL: req.URL}, nil
			}
			answer := forecastBody
			if b := body.Load(); b != nil {
				answer = *b
			}
			return fetch.Response{Status: 200, URL: req.URL, Headers: map[string]string{"Content-Type": "application/json"}, Body: answer, Encoding: "text"}, nil
		},
	}, c.now)
	r := &directRuns{svc: svc}
	limit := &atomic.Int32{}
	limit.Store(4)
	off := &atomic.Bool{}
	src := sources.New(sources.Deps{
		Off:       func(context.Context) (map[string]bool, error) { return map[string]bool{"weather-now": off.Load()}, nil },
		Limit:     func() int { return int(limit.Load()) },
		Offline:   offline.Load,
		Repairing: func(_ context.Context, ref string) bool { return repairs.Load() && ref == "weather-now#forecast" },
		Hide:      func(b []byte) []byte { return []byte(strings.ReplaceAll(string(b), "s3cret", "[hidden]")) },
		Q:         st.Q, Skills: svc, Runs: r, Now: c.now, Seed: func() string { return "seed" },
		Retry:   func(string, string, int) time.Duration { return 2 * time.Minute },
		Changed: func(slug string) { mu.Lock(); touched = append(touched, slug); mu.Unlock() },
	})
	r.src = src
	svc.SetSources(src)
	return env{spy: sp, svc: svc, src: src, runs: r, clock: c, data: data, fetched: &fetched, fail: &fail, touched: &touched, limit: limit, offline: offline, repairs: repairs, off: off, body: body, down: down}
}

func saveAndApprove(t *testing.T, e env, slug string, files scripthost.Files) skills.Skill {
	t.Helper()
	sk, err := e.svc.Save(t.Context(), slug, files, "x", "Agent")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range sk.Functions {
		names = append(names, f.Name)
	}
	rv, err := e.svc.Review(t.Context(), slug)
	if err != nil {
		t.Fatal(err)
	}
	if sk, err = e.svc.ApproveAnyway(t.Context(), slug, names, rv.Shown); err != nil {
		t.Fatal(err)
	}
	return sk
}

type drawn struct {
	Size       string
	Definition json.RawMessage
}

func render(t *testing.T, e env, slug, name string, params map[string]string) []drawn {
	t.Helper()
	out, err := e.svc.Render(t.Context(), slug, name, params, nil)
	if err != nil {
		t.Fatal(err)
	}
	var d []drawn
	if json.Unmarshal(out, &d) != nil {
		return []drawn{{Definition: out}}
	}
	return d
}

func TestTheWeatherModuleRunsItsSourceAndDrawsWhatItAnswered(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	sk := saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather})
	if sk.Kind != "widget" {
		t.Fatalf("kind %q", sk.Kind)
	}
	var src *scripthost.FnSpec
	for _, f := range sk.Functions {
		if f.Name == "forecast" {
			src = &f.FnSpec
		}
	}
	if src == nil || src.Source == nil || src.Source.Minutes != 30 || strings.Join(src.Source.Hosts, ",") != "api.open-meteo.com" || strings.Join(src.Needs, ",") != "db,net" {
		t.Fatalf("the source is described as %+v", src)
	}
	before := render(t, e, "weather-now", "widget", nil)
	if len(before) != 2 || !strings.Contains(string(before[0].Definition), `"big":"-"`) {
		t.Fatalf("before the source ran: %+v", before)
	}
	if n := e.src.Tick(ctx); n != 1 {
		t.Fatalf("started %d", n)
	}
	if len(*e.fetched) != 1 || !strings.Contains((*e.fetched)[0], "latitude=52.52&longitude=13.41") {
		t.Fatalf("fetched %v", *e.fetched)
	}
	got := render(t, e, "weather-now", "widget", nil)
	if !strings.Contains(string(got[0].Definition), `"big":"4°"`) || !strings.Contains(string(got[0].Definition), `"scene":"rain"`) {
		t.Fatalf("small: %s", got[0].Definition)
	}
	if !strings.Contains(string(got[1].Definition), `"figure":"curve"`) || strings.Contains(string(got[1].Definition), "updated earlier") {
		t.Fatalf("medium: %s", got[1].Definition)
	}
	for _, d := range got {
		if _, err := widgetdef.Parse(versioned(t, d.Definition)); err != nil {
			t.Fatalf("%s: %v", d.Definition, err)
		}
	}
	if len(*e.touched) != 1 || (*e.touched)[0] != "weather-now" {
		t.Fatalf("views told %v", *e.touched)
	}
	if n := e.src.Tick(ctx); n != 0 {
		t.Fatalf("ran again before its time: %d", n)
	}
	e.clock.add(31 * time.Minute)
	*e.fail = agenttools.ErrUnavailable
	if n := e.src.Tick(ctx); n != 1 {
		t.Fatalf("started %d after its period", n)
	}
	st, err := e.src.List(ctx, "weather-now")
	if err != nil || len(st) != 1 || st[0].State != sources.StateOffline || st[0].Reason != sources.ReasonUnreachable || st[0].Attempts != 1 || st[0].NextAt != e.clock.now().Add(2*time.Minute).Unix() {
		t.Fatalf("after an outage: %+v %v", st, err)
	}
	stale := render(t, e, "weather-now", "widget", nil)
	if !strings.Contains(string(stale[0].Definition), `"big":"4°"`) || !strings.Contains(string(stale[0].Definition), "updated earlier") {
		t.Fatalf("the last good data is not shown as stale: %s", stale[0].Definition)
	}
	*e.fail = nil
	e.clock.add(2 * time.Minute)
	if n := e.src.Tick(ctx); n != 1 {
		t.Fatalf("the retry did not start: %d", n)
	}
	if st, _ = e.src.List(ctx, "weather-now"); st[0].State != sources.StateFresh || st[0].Reason != "" || st[0].Attempts != 0 {
		t.Fatalf("after the retry: %+v", st)
	}
}

func TestASourceReachesOnlyItsOwnHosts(t *testing.T) {
	e := newEnv(t)
	narrow := strings.Replace(weather, `export const meta = { name: "Weather now", hosts: ["api.open-meteo.com"] }`,
		`export const meta = { name: "Weather now", hosts: ["api.open-meteo.com", "api.example.com"] }`, 1)
	narrow = strings.Replace(narrow, `source({ every: "30m" }`, `source({ every: "30m", hosts: ["api.example.com"] }`, 1)
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": narrow})
	if n := e.src.Tick(t.Context()); n != 1 {
		t.Fatalf("started %d", n)
	}
	st, err := e.src.List(t.Context(), "weather-now")
	if err != nil || len(st) != 1 || st[0].State != sources.StateBroken || st[0].Reason != sources.ReasonCode || st[0].UpdatedAt != 0 {
		t.Fatalf("a host outside the source's own list was reached: %+v %v", st, err)
	}
	if len(*e.fetched) != 0 {
		t.Fatalf("fetched %v", *e.fetched)
	}
}

func TestASourceIsRefusedOutsideItsLimits(t *testing.T) {
	for name, edit := range map[string][2]string{
		"every 5 minutes":    {`source({ every: "30m" }`, `source({ every: "5m" }`},
		"a host not in meta": {`source({ every: "30m" }`, `source({ every: "30m", hosts: ["api.example.com"] }`},
		"around with hourly": {`source({ every: "30m" }`, `source({ every: "hourly", around: "07:00" }`},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			src := strings.Replace(weather, edit[0], edit[1], 1)
			if _, err := e.svc.Save(t.Context(), "weather-now", scripthost.Files{"index.tsx": src}, "x", "Agent"); err == nil {
				t.Fatal("saved")
			}
		})
	}
}

func TestARenderNeverFetches(t *testing.T) {
	e := newEnv(t)
	bad := strings.Replace(weather, "const { data, stale } = useSource(forecast)", `fetch("https://api.open-meteo.com/x")
    const { data, stale } = useSource(forecast)`, 1)
	_, err := e.svc.Save(t.Context(), "weather-now", scripthost.Files{"index.tsx": bad}, "x", "Agent")
	if err == nil {
		saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": bad})
		_, err = e.svc.Render(t.Context(), "weather-now", "widget", nil, nil)
	}
	if len(*e.fetched) != 0 {
		t.Fatalf("fetched %v", *e.fetched)
	}
	if got := e.spy.of("widget"); err == nil && strings.Join(got, ",") != "db" {
		t.Fatalf("a view session got %v", got)
	}
}

func TestAViewSessionGetsOnlyItsDatabase(t *testing.T) {
	e := newEnv(t)
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather})
	if n := e.src.Tick(t.Context()); n != 1 {
		t.Fatalf("started %d", n)
	}
	render(t, e, "weather-now", "widget", nil)
	if got := e.spy.of("widget"); strings.Join(got, ",") != "db" {
		t.Fatalf("a view session got %v", got)
	}
	if got := e.spy.of("forecast"); !slices.Contains(got, "http") {
		t.Fatalf("a source session got %v", got)
	}
}

func TestASourceThatCannotRunShowsWhy(t *testing.T) {
	for name, stop := range map[string]func(e env){
		"revoked before its run": func(e env) {
			e.runs.before = func() {
				if _, err := e.svc.Revoke(context.Background(), "weather-now", "forecast"); err != nil {
					t.Error(err)
				}
			}
		},
		"no place for its run": func(e env) { e.runs.timeout = true },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			ctx := t.Context()
			saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather})
			e.src.Tick(ctx)
			before, _ := e.src.Version(ctx, "weather-now")
			e.clock.add(31 * time.Minute)
			stop(e)
			if n := e.src.Tick(ctx); n != 1 {
				t.Fatalf("started %d", n)
			}
			st, err := e.src.List(ctx, "weather-now")
			if err != nil || len(st) != 1 || st[0].State != sources.StateStale || st[0].Reason != sources.ReasonNotStarted || st[0].Attempts != 1 {
				t.Fatalf("%+v %v", st, err)
			}
			if after, _ := e.src.Version(ctx, "weather-now"); after == before {
				t.Fatal("the views were not told")
			}
			if name == "no place for its run" {
				if w := render(t, e, "weather-now", "widget", nil); !strings.Contains(string(w[0].Definition), "updated earlier") {
					t.Fatalf("shown as fresh: %s", w[0].Definition)
				}
			}
		})
	}
}

func TestDataGrownOldIsDrawnAgainAsStale(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather})
	e.src.Tick(ctx)
	fresh, _ := e.src.Version(ctx, "weather-now")
	e.runs.busy = true
	e.clock.add(59 * time.Minute)
	e.src.Tick(ctx)
	if v, _ := e.src.Version(ctx, "weather-now"); v != fresh || len(*e.touched) != 1 {
		t.Fatalf("stale too early: %v", *e.touched)
	}
	e.clock.add(2 * time.Minute)
	e.src.Tick(ctx)
	if v, _ := e.src.Version(ctx, "weather-now"); v == fresh || len(*e.touched) != 2 {
		t.Fatalf("the views were not told: %v", *e.touched)
	}
	e.src.Tick(ctx)
	if len(*e.touched) != 2 {
		t.Fatalf("told on every pass: %v", *e.touched)
	}
	if w := render(t, e, "weather-now", "widget", nil); !strings.Contains(string(w[0].Definition), "updated earlier") {
		t.Fatalf("shown as fresh: %s", w[0].Definition)
	}
}

func TestNewSettingsRunTheSourcesAgain(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather})
	e.src.Tick(ctx)
	e.clock.add(time.Minute)
	if n := e.src.Tick(ctx); n != 0 {
		t.Fatalf("started %d", n)
	}
	if err := e.data.KVSet(ctx, agentdata.Owner{Kind: "skill", ID: "weather-now"}, skills.ViewConfig, json.RawMessage(`{"lat":48.1,"lon":11.6}`), "owner"); err != nil {
		t.Fatal(err)
	}
	if n := e.src.Tick(ctx); n != 1 {
		t.Fatalf("started %d after the settings changed", n)
	}
	if got := (*e.fetched)[len(*e.fetched)-1]; !strings.Contains(got, "latitude=48.1&longitude=11.6") {
		t.Fatalf("fetched %s", got)
	}
	if n := e.src.Tick(ctx); n != 0 {
		t.Fatalf("started %d again", n)
	}
}

func TestSourcesNeverTakeMoreOfTheQueueThanTheLimit(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather})
	e.limit.Store(1)
	e.runs.queued = []runs.SkillRun{{Ref: "other#load", CallerKind: skills.CallerSource}}
	if n := e.src.Tick(ctx); n != 0 {
		t.Fatalf("started %d past the limit", n)
	}
	e.limit.Store(4)
	e.runs.queued = []runs.SkillRun{{Ref: "weather-now#forecast", CallerKind: skills.CallerWidget}}
	if n := e.src.Tick(ctx); n != 0 {
		t.Fatalf("started %d while it ran", n)
	}
	e.runs.queued = []runs.SkillRun{{Ref: "other#load", CallerKind: skills.CallerSource}}
	if n := e.src.Tick(ctx); n != 1 {
		t.Fatalf("started %d with room", n)
	}
}

func TestSourcesWaitWhileTheModuleIsEdited(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather})
	if err := e.svc.Hold(ctx, skills.Caller{Kind: "agent", ID: "a1"}, "Agent", "weather-now"); err != nil {
		t.Fatal(err)
	}
	if n := e.src.Tick(ctx); n != 0 {
		t.Fatalf("started %d while edited", n)
	}
	if _, err := e.svc.EndEditing(ctx, "weather-now"); err != nil {
		t.Fatal(err)
	}
	if n := e.src.Tick(ctx); n != 1 {
		t.Fatalf("started %d after", n)
	}
}

func TestKeptDataIsMaskedAndOldCodeIsStale(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	spec := scripthost.SourceSpec{Every: "30m", Minutes: 30, Retry: "transient"}
	e.src.Keep(ctx, skills.SourceResult{Slug: "m", Name: "s", Tree: "t1", Spec: spec, Data: json.RawMessage(`{"token":"s3cret"}`)})
	f := e.src.Frame(ctx, "m", "t1", map[string]scripthost.SourceSpec{"s": spec})
	l, ok := f["s"].(sources.Loaded)
	if !ok || string(l.Data) != `{"token":"[hidden]"}` || l.Stale {
		t.Fatalf("%+v", f)
	}
	if l = e.src.Frame(ctx, "m", "t2", map[string]scripthost.SourceSpec{"s": spec})["s"].(sources.Loaded); !l.Stale {
		t.Fatalf("data of other code is fresh: %+v", l)
	}
}

func TestTheScanModuleLinksItsPageAndKeepsWhatWasCaptured(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	migrate(t, e, saveAndApprove(t, e, "scan-docs", scripthost.Files{"index.tsx": scan}))
	w := render(t, e, "scan-docs", "widget", nil)
	if len(w) != 1 || !strings.Contains(string(w[0].Definition), `"big":"0"`) {
		t.Fatalf("%+v", w)
	}
	def, err := widgetdef.Parse(versioned(t, w[0].Definition))
	if err != nil {
		t.Fatal(err)
	}
	link := def.Face.Buttons[0].Action
	l, err := widgetdef.ParseLink(link)
	if err != nil || l.Module != "scan-docs" || l.Page != "scan" || link != "open:page:scan-docs/scan?mode=document" {
		t.Fatalf("%q %+v %v", link, l, err)
	}
	sk, err := e.svc.Get(ctx, "scan-docs")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sk.PageLink(l); err != nil {
		t.Fatalf("the link is not to a declared page: %v", err)
	}
	page := render(t, e, "scan-docs", "scan", map[string]string{"mode": "qr"})
	if !strings.Contains(string(page[0].Definition), `"type":"capture"`) || !strings.Contains(string(page[0].Definition), `"action":"scan-docs#save"`) || !strings.Contains(string(page[0].Definition), "Scan a code") {
		t.Fatalf("page %s", page[0].Definition)
	}
	in := json.RawMessage(`{"asset":"asset:` + strings.Repeat("a", 64) + `","code":{"value":"X-1","format":"qr"}}`)
	if _, err := e.svc.Call(ctx, skills.Caller{Kind: skills.CallerPage}, "scan-docs#save", in, skills.Hooks{}); err != nil {
		t.Fatal(err)
	}
	if w = render(t, e, "scan-docs", "widget", nil); !strings.Contains(string(w[0].Definition), `"big":"1"`) {
		t.Fatalf("after a capture: %s", w[0].Definition)
	}
	rows, err := e.data.Query(ctx, agentdata.Owner{Kind: "skill", ID: "scan-docs"}, "main", "select code from docs", nil, sqlview.ModeRead)
	if err != nil || !strings.Contains(string(mustJSON(t, rows)), "X-1") {
		t.Fatalf("%+v %v", rows, err)
	}
}

func versioned(t *testing.T, def json.RawMessage) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(def, &m); err != nil {
		t.Fatal(err)
	}
	m["version"], m["id"] = 1, "w"
	return mustJSON(t, m)
}

func migrate(t *testing.T, e env, sk skills.Skill) {
	t.Helper()
	for _, d := range sk.Meta.Databases {
		if _, err := e.data.Migrate(t.Context(), agentdata.Owner{Kind: "skill", ID: sk.Slug}, d.File, d.Migrations); err != nil {
			t.Fatal(err)
		}
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestABusyQueueTriesAgainSoon(t *testing.T) {
	e := newEnv(t)
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather})
	e.runs.busy = true
	if n := e.src.Tick(t.Context()); n != 0 {
		t.Fatalf("started %d", n)
	}
	st, _ := e.src.List(t.Context(), "weather-now")
	if len(st) != 1 || st[0].NextAt != e.clock.now().Add(sources.Busy).Unix() {
		t.Fatalf("%+v", st)
	}
	e.runs.busy = false
	e.clock.add(sources.Busy)
	if n := e.src.Tick(t.Context()); n != 1 {
		t.Fatalf("started %d", n)
	}
}

func TestAPendingSourceNeverRuns(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.Save(t.Context(), "weather-now", scripthost.Files{"index.tsx": weather}, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	if n := e.src.Tick(t.Context()); n != 0 || len(*e.fetched) != 0 {
		t.Fatalf("an unapproved source ran: %d %v", n, *e.fetched)
	}
}

func TestADeletedModuleForgetsItsSources(t *testing.T) {
	e := newEnv(t)
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather})
	e.src.Tick(t.Context())
	if err := e.src.Forget(t.Context(), "weather-now"); err != nil {
		t.Fatal(err)
	}
	if st, err := e.src.List(t.Context(), "weather-now"); err != nil || len(st) != 1 || st[0].State != sources.StateWaiting || st[0].UpdatedAt != 0 {
		t.Fatalf("%+v %v", st, err)
	}
	if v, err := e.src.Version(t.Context(), "weather-now"); err != nil || v != "" {
		t.Fatalf("%q %v", v, err)
	}
}

func TestAModuleTestDrawsItsWidgetAndPageWithTheirLinks(t *testing.T) {
	e := newEnv(t)
	for _, name := range []string{"index.test.tsx", "test.ts"} {
		t.Run(name, func(t *testing.T) {
			files := scripthost.Files{"index.tsx": scan, name: `import { test, expect, testWidget, testPage } from "popcan/test"
import widget, { scan } from "./index.tsx"

test("fits", () => testWidget(widget))
test("draws the page", async () => {
  const p = await testPage(scan)
  expect(p.blocks.some((b) => b.type === "capture")).toBe(true)
})
`}
			run := e.svc.TestFiles(t.Context(), "scan-docs", files)
			if run.Error != "" || len(run.Results) != 2 || slices.ContainsFunc(run.Results, func(o scripthost.TestOutcome) bool { return !o.OK }) {
				t.Fatalf("%+v", run)
			}
		})
	}
}

func TestProblemsOfAModuleNameItsEntry(t *testing.T) {
	e := newEnv(t)
	ps := e.svc.Problems(t.Context(), scripthost.Files{"index.tsx": weather}, fmt.Errorf("%w: broken", skills.ErrInvalid))
	if len(ps) == 0 || slices.ContainsFunc(ps, func(p skills.CodeProblem) bool { return p.File == "index.ts" }) {
		t.Fatalf("%+v", ps)
	}
}
