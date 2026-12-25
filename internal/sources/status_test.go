package sources_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/sources"
)

func (e env) status(t *testing.T) sources.SourceStatus {
	t.Helper()
	l, err := e.src.List(t.Context(), "weather-now")
	if err != nil || len(l) != 1 {
		t.Fatalf("%+v %v", l, err)
	}
	return l[0]
}

func TestTheLastGoodDataStaysStaleThroughABreakAndItsRepair(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather})
	shows := func(when string, stale bool) {
		t.Helper()
		w := string(render(t, e, "weather-now", "widget", nil)[0].Definition)
		if !strings.Contains(w, `"big":"4°"`) || strings.Contains(w, "updated earlier") != stale {
			t.Fatalf("%s: %s", when, w)
		}
	}
	e.src.Tick(ctx)
	good := e.status(t)
	shows("fresh", false)
	e.clock.add(31 * time.Minute)
	changed := `{"now":{"temperature_2m":3.6,"weather_code":63}}`
	e.body.Store(&changed)
	e.src.Tick(ctx)
	if st := e.status(t); st.State != sources.StateBroken || st.Reason != sources.ReasonCode || st.UpdatedAt != good.UpdatedAt || st.NextAt <= e.clock.now().Unix() {
		t.Fatalf("%+v", st)
	}
	shows("broken", true)
	e.repairs.Store(true)
	if st := e.status(t); st.State != sources.StateRepairing || st.Reason != sources.ReasonCode {
		t.Fatalf("%+v", st)
	}
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": strings.ReplaceAll(strings.ReplaceAll(weather, "r.current.", "r.now."), "hours: r.hourly.temperature_2m", "hours: [1, 2]")})
	shows("the fix is applied and did not run yet", true)
	e.repairs.Store(false)
	if n := e.src.Tick(ctx); n != 1 {
		t.Fatalf("the fixed code started %d", n)
	}
	shows("fixed", false)
	if st := e.status(t); st.State != sources.StateFresh || st.Reason != "" || st.UpdatedAt != e.clock.now().Unix() {
		t.Fatalf("%+v", st)
	}
}

func TestSourcesPauseOfflineButForAProbeAndCatchUpOnce(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather})
	saveAndApprove(t, e, "weather-two", scripthost.Files{"index.tsx": weather})
	saveAndApprove(t, e, "local-one", scripthost.Files{"index.tsx": strings.Replace(strings.Replace(weather, `, hosts: ["api.open-meteo.com"]`, "", 1),
		"const url = `https://api.open-meteo.com/v1/forecast?latitude=${config.lat}&longitude=${config.lon}&current=temperature_2m,weather_code&hourly=temperature_2m&forecast_hours=12`\n  const r = await fetch(url).then((x) => x.json())",
		"const r = { current: { temperature_2m: 1, weather_code: 0 }, hourly: { temperature_2m: [1, 2] } }", 1)})
	e.offline.Store(true)
	*e.fail = agenttools.ErrUnavailable
	if n := e.src.Tick(ctx); n != 2 {
		t.Fatalf("started %d: want the local one and one probe (%v)", n, e.runs.refs)
	}
	if !slices.Contains(e.runs.refs, "local-one#forecast") || len(*e.fetched) != 1 {
		t.Fatalf("%v, fetched %v", e.runs.refs, *e.fetched)
	}
	if n := e.src.Tick(ctx); n != 0 {
		t.Fatalf("a second probe at once: %d", n)
	}
	e.clock.add(sources.Probe)
	if n := e.src.Tick(ctx); n != 1 || len(*e.fetched) != 2 {
		t.Fatalf("no probe after its wait: %d", n)
	}
	if st := e.status(t); st.State != sources.StateOffline || !st.Paused {
		t.Fatalf("%+v", st)
	}
	e.offline.Store(false)
	*e.fail = nil
	e.src.Back()
	before := len(*e.fetched)
	if n := e.src.Tick(ctx); n != 2 || len(*e.fetched) != before+2 {
		t.Fatalf("caught up with %d", n)
	}
	if n := e.src.Tick(ctx); n != 0 {
		t.Fatalf("caught up twice: %d", n)
	}
	if st := e.status(t); st.State != sources.StateFresh || st.Paused {
		t.Fatalf("%+v", st)
	}
}

func TestTheCatchUpKeepsWithinTheLimit(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather})
	saveAndApprove(t, e, "weather-two", scripthost.Files{"index.tsx": weather})
	*e.fail = agenttools.ErrUnavailable
	e.src.Tick(ctx)
	*e.fail = nil
	e.limit.Store(1)
	e.src.Back()
	if a, b, c := e.src.Tick(ctx), e.src.Tick(ctx), e.src.Tick(ctx); a != 1 || b != 1 || c != 0 {
		t.Fatalf("started %d, %d, %d", a, b, c)
	}
}

func TestTheOwnerRunsASourceNow(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	if _, err := e.src.Run(ctx, "weather-now", "forecast"); !errors.Is(err, sources.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := e.src.List(ctx, "weather-now"); !errors.Is(err, sources.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := e.svc.Save(ctx, "weather-now", scripthost.Files{"index.tsx": weather}, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.src.Run(ctx, "weather-now", "forecast"); !errors.Is(err, sources.ErrNotReady) {
		t.Fatal(err)
	}
	if st := e.status(t); st.CanRun || st.NextAt != 0 || st.State != sources.StateWaiting || st.Every != "30m" {
		t.Fatalf("unapproved: %+v", st)
	}
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather})
	if _, err := e.src.Run(ctx, "weather-now", "widget"); !errors.Is(err, sources.ErrNotFound) {
		t.Fatal(err)
	}
	e.runs.queued = []runs.SkillRun{{Ref: "weather-now#forecast", CallerKind: skills.CallerSource}}
	if _, err := e.src.Run(ctx, "weather-now", "forecast"); !errors.Is(err, sources.ErrRunning) {
		t.Fatal(err)
	}
	if st := e.status(t); !st.Running {
		t.Fatalf("%+v", st)
	}
	e.runs.queued = nil
	e.offline.Store(true)
	id, err := e.src.Run(ctx, "weather-now", "forecast")
	if err != nil || id == "" {
		t.Fatal(id, err)
	}
	st := e.status(t)
	if st.State != sources.StateFresh || st.UpdatedAt != e.clock.now().Unix() || !st.CanRun || st.NextAt <= e.clock.now().Unix() {
		t.Fatalf("%+v", st)
	}
	e.offline.Store(false)
	if n := e.src.Tick(ctx); n != 0 {
		t.Fatalf("it ran again on the next pass: %d", n)
	}
	e.runs.busy = true
	if _, err := e.src.Run(ctx, "weather-now", "forecast"); !errors.Is(err, runs.ErrQueueFull) {
		t.Fatal(err)
	}
}

func TestTheReasonOfAFailureIsTheServersOwnWord(t *testing.T) {
	const secret = "words of the page"
	for name, c := range map[string]struct {
		body string
		want string
	}{
		"too large":  {`return "x".repeat(300 * 1024)`, sources.ReasonTooLarge},
		"unexpected": {`assert("list", "` + secret + `" === ""); return {}`, sources.ReasonUnexpected},
		"code":       {`throw new Error("` + secret + `")`, sources.ReasonCode},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			a, b := strings.Index(weather, "  const url = "), strings.Index(weather, "})\n\nconst sceneOf")
			src := strings.Replace(weather[:a]+"  "+c.body+"\n"+weather[b:], `, hosts: ["api.open-meteo.com"]`, "", 1)
			saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": src})
			e.src.Tick(t.Context())
			st := e.status(t)
			if st.State != sources.StateBroken || st.Reason != c.want {
				t.Fatalf("%+v", st)
			}
			if b, _ := json.Marshal(st); strings.Contains(string(b), secret) {
				t.Fatalf("the script's words reached the panel: %s", b)
			}
		})
	}
}

func twoHosts(body string) string {
	a, b := strings.Index(weather, "  const url = "), strings.Index(weather, "})\n\nconst sceneOf")
	return strings.Replace(weather[:a]+body+weather[b:], `hosts: ["api.open-meteo.com"]`, `hosts: ["a.example.com", "b.example.com"]`, 1)
}

func TestAnOutageOfOneHostIsNoBreakWhenAnotherAnswers(t *testing.T) {
	for name, body := range map[string]string{
		"together": `  const [a, b] = await Promise.all([fetch("https://a.example.com/x"), fetch("https://b.example.com/y")])
  if (!a.ok || !b.ok) throw new Error("no answer")
  return {}
`,
		"one after the other": `  const a = await fetch("https://a.example.com/x")
  const b = await fetch("https://b.example.com/y")
  if (!a.ok || !b.ok) throw new Error("no answer")
  return {}
`,
	} {
		t.Run(name, func(t *testing.T) {
			for _, host := range []string{"a.example.com", "b.example.com"} {
				e := newEnv(t)
				saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": twoHosts(body)})
				e.down.Store(&host)
				e.src.Tick(t.Context())
				if st := e.status(t); st.State != sources.StateOffline || st.Reason != sources.ReasonUnreachable || st.NextAt != e.clock.now().Add(2*time.Minute).Unix() {
					t.Fatalf("%s is down: %+v", host, st)
				}
			}
		})
	}
}

func TestARunNowThatCannotStartLeavesTheSchedule(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather})
	e.src.Tick(ctx)
	before := e.status(t)
	if before.NextAt <= e.clock.now().Add(sources.Busy).Unix() {
		t.Fatalf("the regular time is too near to tell: %+v", before)
	}
	e.runs.busy = true
	if _, err := e.src.Run(ctx, "weather-now", "forecast"); !errors.Is(err, runs.ErrQueueFull) {
		t.Fatal(err)
	}
	if st := e.status(t); st.NextAt != before.NextAt {
		t.Fatalf("next run moved from %d to %d", before.NextAt, st.NextAt)
	}
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather + "\n"})
	e.runs.busy = true
	if _, err := e.src.Run(ctx, "weather-now", "forecast"); !errors.Is(err, runs.ErrQueueFull) {
		t.Fatal(err)
	}
	e.runs.busy = false
	if n := e.src.Tick(ctx); n != 1 {
		t.Fatalf("the new code did not run at once: %d", n)
	}
}

func TestAProbeThatCannotStartIsNotSpent(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather})
	e.offline.Store(true)
	e.runs.busy = true
	e.src.Tick(ctx)
	e.runs.busy = false
	e.clock.add(sources.Busy)
	if n := e.src.Tick(ctx); n != 1 {
		t.Fatalf("the probe waits although none ran: %d", n)
	}
}

func TestTheOtherBrokenSourcesRunAgainAfterARepair(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather})
	saveAndApprove(t, e, "weather-two", scripthost.Files{"index.tsx": weather})
	broken := `{}`
	e.body.Store(&broken)
	e.src.Tick(ctx)
	next := e.status(t).NextAt
	for _, ref := range []string{"weather-now#forecast", "weather-two#other", "nonsense"} {
		e.src.Recheck(ctx, ref)
		if st := e.status(t); st.State != sources.StateBroken || st.NextAt != next {
			t.Fatalf("after %s: %+v", ref, st)
		}
	}
	e.src.Recheck(ctx, "weather-now#other")
	if st := e.status(t); st.NextAt != e.clock.now().Unix() {
		t.Fatalf("%+v", st)
	}
	e.clock.add(31 * time.Minute)
	*e.fail = agenttools.ErrUnavailable
	e.src.Tick(ctx)
	next = e.status(t).NextAt
	e.src.Recheck(ctx, "weather-now#other")
	if st := e.status(t); st.State != sources.StateOffline || st.NextAt != next {
		t.Fatalf("an outage lost its back-off: %+v", st)
	}
}

func TestTheScheduleOfAServiceThatIsOffWaits(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	saveAndApprove(t, e, "weather-now", scripthost.Files{"index.tsx": weather})
	e.off.Store(true)
	if n := e.src.Tick(ctx); n != 0 {
		t.Fatalf("%d started", n)
	}
	if _, err := e.src.Run(ctx, "weather-now", "forecast"); !errors.Is(err, sources.ErrNotReady) {
		t.Fatal(err)
	}
	if st := e.status(t); !st.Off || st.CanRun || st.NextAt != 0 {
		t.Fatalf("%+v", st)
	}
	e.off.Store(false)
	if n := e.src.Tick(ctx); n != 1 {
		t.Fatalf("%d started after it was on again", n)
	}
	if st := e.status(t); st.Off || st.TriedAt != e.clock.now().Unix() {
		t.Fatalf("%+v", st)
	}
}
