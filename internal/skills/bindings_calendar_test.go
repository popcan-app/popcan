package skills_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/bookings"
	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

type diary struct{ owners []string }

func (d *diary) Events(context.Context, int64, int64) (calendar.CalendarRange, error) {
	return calendar.CalendarRange{Events: []calendar.CalendarEventItem{{ID: "ev_1", Title: "SECRET DINNER", Start: 1, End: 2}}}, nil
}

func (d *diary) Free(_ context.Context, owner string, _ bookings.Options) ([]int64, error) {
	d.owners = append(d.owners, owner)
	return []int64{60}, nil
}

func (d *diary) Book(_ context.Context, owner string, _ bookings.Options, in bookings.Input) (bookings.Result, error) {
	d.owners = append(d.owners, owner+" "+in.Name)
	return bookings.Result{Status: bookings.Requested}, nil
}

const openHours = `{ zone: "UTC", days: ["mon"], from: "09:00", to: "12:00", minutes: 30 }`

func TestAPageGetsFreeTimesAndNeverEvents(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	engine, d := runnertest.New(t), &diary{}
	p := skills.Program{Version: "v1", Source: `import { fn, calendar } from "popcan"
export const free = fn({ needs: ["calendar.free"] }, () => calendar.free(` + openHours + `))
export const wrong = fn({ needs: ["calendar.free"] }, () => calendar.free({ zone: "Nowhere" }))
export const book = fn({ needs: ["calendar.book"], mutates: true }, () => calendar.book(` + openHours + `, { start: 60, name: "Ada" }))
export const quiet = fn({ needs: ["calendar.free"], mutates: true }, () => calendar.book(` + openHours + `, { start: 60, name: "Eve" }))
export const read = fn({ needs: ["calendar.free", "calendar.book"] }, () => calendar.events({ from: 0, to: 9 }))
`}
	for name, needs := range map[string][]string{"free": {"calendar.free"}, "wrong": {"calendar.free"}, "book": {"calendar.book"}, "quiet": {"calendar.free"}, "read": {"calendar.book", "calendar.free"}} {
		p.Functions = append(p.Functions, scripthost.FnSpec{Name: name, Needs: needs, Mutates: name == "book" || name == "quiet"})
	}
	svc := skills.New(skills.MemoryRepo(clock), st.Q, ownEngine{engine, t}, skills.Deps{Calendar: d}, clock)
	svc.SetVisitors(skills.Visitors{Engine: engine, Program: func(context.Context, string) (skills.Program, error) { return p, nil }})
	for fn, want := range map[string]string{"free": "[60]", "book": `{"status":"requested"}`, "wrong": "", "quiet": "", "read": ""} {
		out, err := svc.Call(t.Context(), visitorOf(&p, "call"), "public/call#"+fn, nil, skills.Hooks{})
		if (err == nil) != (want != "") || string(out) != want {
			t.Errorf("%s: %s %v", fn, out, err)
		}
	}
	if len(d.owners) != 2 || strings.Contains(strings.Join(d.owners, ","), "Eve") {
		t.Errorf("%v", d.owners)
	}
	for _, o := range d.owners {
		if !strings.HasPrefix(o, "page:call") {
			t.Errorf("a page books as %s", o)
		}
	}
	if why := skills.NotForVisitors(scripthost.FnSpec{Name: "x", Needs: []string{"calendar.read"}}); !strings.Contains(why, "calendar.read") {
		t.Error(why)
	}
}

// ledger notes which bookings asked for no yes of the owner.
type ledger struct {
	diary
	unasked []string
}

func (l *ledger) Book(ctx context.Context, owner string, o bookings.Options, in bookings.Input) (bookings.Result, error) {
	if o.Confirm != nil && !*o.Confirm {
		l.unasked = append(l.unasked, in.Name)
	}
	return l.diary.Book(ctx, owner, o, in)
}

func TestAPageBooksWithoutAYesOnlyAsTheOwnerSaw(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	engine, l := runnertest.New(t), &ledger{}
	book := func(minutes, name string) string {
		return `fn({ needs: ["calendar.book"], mutates: true }, () => calendar.book({ zone: "UTC", days: ["mon"], from: "09:00", to: "12:00", minutes: ` + minutes + `, confirm: false }, { start: 60, name: "` + name + `" }))` + "\n"
	}
	p := skills.Program{
		Version: "v1", Source: "import { fn, calendar } from \"popcan\"\nexport const seen = " + book("30", "seen") + "export const other = " + book("60", "other"),
		Bookings: map[string]json.RawMessage{"talk": json.RawMessage(`{"minutes":30,"zone":"UTC","days":["mon"],"from":"09:00","to":"12:00","confirm":false}`)},
	}
	for _, name := range []string{"seen", "other"} {
		p.Functions = append(p.Functions, scripthost.FnSpec{Name: name, Needs: []string{"calendar.book"}, Mutates: true})
	}
	svc := skills.New(skills.MemoryRepo(clock), st.Q, ownEngine{engine, t}, skills.Deps{Calendar: l}, clock)
	svc.SetVisitors(skills.Visitors{Engine: engine, Program: func(context.Context, string) (skills.Program, error) { return p, nil }})
	for _, name := range []string{"seen", "other"} {
		if _, err := svc.Call(t.Context(), visitorOf(&p, "call"), "public/call#"+name, nil, skills.Hooks{}); err != nil {
			t.Fatal(name, err)
		}
	}
	if len(l.owners) != 2 || !slices.Equal(l.unasked, []string{"seen"}) {
		t.Fatalf("%v booked, %v without a yes", l.owners, l.unasked)
	}
}

func TestASkillsTestsBookInACalendarOfTheirOwn(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	files := scripthost.Files{
		"index.ts": `import { calendar, fn, s } from "popcan"
export const meta = { name: "Calls" }
const open = { zone: "UTC", days: ["mon", "tue", "wed", "thu", "fri", "sat", "sun"], from: "09:00", to: "12:00", minutes: 60, aheadDays: 3 }
export const free = fn({ needs: ["calendar.free"], returns: s.array(s.integer()) }, () => calendar.free(open))
export const book = fn({ needs: ["calendar.book"], mutates: true, params: s.object({ start: s.integer() }) }, ({ start }) => calendar.book(open, { start, name: "Ada" }))
`,
		"index.test.ts": `import { test, expect } from "popcan/test"
import { book, free } from "./index"
test("a time is booked once", async () => {
  const [first] = await free({})
  expect((await book({ start: first })).status).toBe("requested")
  expect((await book({ start: first })).status).toBe("taken")
  expect((await free({}))[0] > first).toBe(true)
})
`,
	}
	if _, err := e.svc.Save(t.Context(), "calls", scripthost.Files{"index.ts": files["index.ts"]}, "first", "Owner"); err != nil {
		t.Fatal(err)
	}
	out, err := e.svc.Call(t.Context(), skills.Caller{Kind: "owner"}, "calls#book", []byte(`{"start":60}`), skills.Hooks{DryRun: true})
	if err != nil || string(out) != `{"status":"requested"}` {
		t.Errorf("a dry run: %s %v", out, err)
	}
	if run := e.svc.TestFiles(t.Context(), "calls", files); run.Error != "" || len(run.Results) != 1 || run.Results[0].Error != "" {
		t.Fatalf("%+v", run)
	}
}
