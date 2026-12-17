package sendlimits

import (
	"context"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

type env struct {
	*Service
	st     *store.Store
	global *SendLimitSet
	now    *time.Time
}

func open(t *testing.T, path string) env {
	t.Helper()
	st, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Unix(1_800_000_000, 0)
	e := env{st: st, global: &SendLimitSet{}, now: &now}
	e.Service = New(st.Q, func(context.Context) SendLimitSet { return *e.global }, func() time.Time { return now })
	return e
}

func (e env) take(t *testing.T, channel string, n int, task string) (string, *askform.AskLimit) {
	t.Helper()
	place, stop, err := e.Take(t.Context(), channel, n, task)
	if err != nil {
		t.Fatal(err)
	}
	if (place == "") != (stop != nil) {
		t.Fatal("a message either has a place or a limit that stops it", place, stop)
	}
	return place, stop
}

func TestWindowsRoll(t *testing.T) {
	e := open(t, ":memory:")
	e.global.SMS = SendLimits{Day: new(2), Week: new(3), Month: new(4)}
	pass := func(want string) {
		t.Helper()
		_, stop := e.take(t, SMS, 1, "")
		got := ""
		if stop != nil {
			got = stop.Text()
		}
		if got != want {
			t.Fatalf("%q, want %q", got, want)
		}
	}
	start := *e.now
	pass("")
	*e.now = start.Add(23 * time.Hour)
	pass("")
	pass("2 of 2 SMS today")
	*e.now = start.Add(24*time.Hour - time.Second)
	pass("2 of 2 SMS today")
	*e.now = start.Add(24 * time.Hour)
	pass("")
	pass("3 of 3 SMS in 7 days")
	*e.now = start.Add(7 * 24 * time.Hour)
	pass("")
	pass("4 of 4 SMS in 30 days")
	*e.now = start.Add(30 * 24 * time.Hour)
	pass("")
	e.take(t, Mail, 50, "")
}

func TestUnsetIsNoLimitAndZeroAlwaysAsks(t *testing.T) {
	e := open(t, ":memory:")
	for range 30 {
		e.take(t, SMS, 1, "")
	}
	e.global.SMS.Week = new(0)
	if _, stop := e.take(t, SMS, 1, ""); stop == nil || stop.Limit != 0 || stop.Period != askform.PeriodWeek || stop.Used != 30 {
		t.Fatalf("%+v", stop)
	}
}

func TestALimitOfZeroIsNamedBeforeAUsedUpOne(t *testing.T) {
	e := open(t, ":memory:")
	ctx := t.Context()
	set := SendLimitSet{SMS: SendLimits{Day: new(0)}}
	if err := e.SetTask(ctx, "task_a", set); err != nil {
		t.Fatal(err)
	}
	e.global.SMS.Month = new(2)
	e.take(t, SMS, 2, "")
	if _, stop := e.take(t, SMS, 1, "task_a"); stop == nil || stop.Limit != 0 || stop.Task != "task_a" || stop.Period != askform.PeriodDay {
		t.Fatalf("raising the named limit would change nothing: %+v", stop)
	}
	if _, stop := e.take(t, SMS, 1, ""); stop == nil || stop.Limit != 2 {
		t.Fatalf("%+v", stop)
	}
	e.global.SMS = SendLimits{Day: new(0), Week: new(0), Month: new(0)}
	for _, task := range []string{"", "task_a"} {
		if _, stop := e.take(t, SMS, 1, task); stop == nil || stop.Task != "" || stop.Text() != "every SMS waits for a yes" {
			t.Fatalf("%+v", stop)
		}
	}
	e.take(t, Mail, 1, "task_a")
}

func TestAMailCountsItsRecipients(t *testing.T) {
	e := open(t, ":memory:")
	e.global.Mail.Day = new(20)
	e.take(t, Mail, 18, "")
	if _, stop := e.take(t, Mail, 3, ""); stop == nil || stop.Text() != "18 of 20 mail recipients today, and this message has 3" {
		t.Fatalf("%+v", stop)
	}
	e.take(t, Mail, 2, "")
	for _, n := range []int{0, -5} {
		if _, _, err := e.Take(t.Context(), Mail, n, ""); err == nil {
			t.Error("took a place for", n)
		}
	}
	if _, _, err := e.Take(t.Context(), "fax", 1, ""); err == nil {
		t.Error("an unknown channel has no limits")
	}
}

func TestTheStricterLimitWins(t *testing.T) {
	e := open(t, ":memory:")
	ctx := t.Context()
	e.global.SMS.Day = new(3)
	if err := e.SetTask(ctx, "task_a", SendLimitSet{SMS: SendLimits{Day: new(1)}}); err != nil {
		t.Fatal(err)
	}
	if err := e.SetTask(ctx, "task_b", SendLimitSet{SMS: SendLimits{Day: new(50)}}); err != nil {
		t.Fatal(err)
	}
	e.take(t, SMS, 1, "task_a")
	if _, stop := e.take(t, SMS, 1, "task_a"); stop == nil || stop.Task != "task_a" {
		t.Fatalf("%+v", stop)
	}
	e.take(t, SMS, 1, "task_b")
	e.take(t, SMS, 1, "")
	if _, stop := e.take(t, SMS, 1, "task_b"); stop == nil || stop.Task != "" || stop.Used != 3 {
		t.Fatalf("a task's own limit raised the server's: %+v", stop)
	}
	u, err := e.Usage(ctx, "task_a")
	if err != nil || u.SMS.Day.Used != 1 || *u.SMS.Day.Limit != 1 || u.SMS.Week.Limit != nil || len(u.Waiting) != 0 {
		t.Fatalf("%+v %v", u, err)
	}
	if u, err = e.Usage(ctx, ""); err != nil || u.SMS.Day.Used != 3 || *u.SMS.Day.Limit != 3 || u.Mail.Month.Used != 0 {
		t.Fatalf("%+v %v", u, err)
	}
}

func TestMessagesAtOnceDoNotPassTogether(t *testing.T) {
	e := open(t, filepath.Join(t.TempDir(), "popcan.db"))
	e.global.SMS.Day = new(5)
	var wg sync.WaitGroup
	var mu sync.Mutex
	passed := 0
	for range 40 {
		wg.Go(func() {
			place, _, err := e.Take(t.Context(), SMS, 1, "")
			if err != nil {
				t.Error(err)
			}
			if place != "" {
				mu.Lock()
				passed++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if passed != 5 {
		t.Fatal(passed, "passed a limit of 5")
	}
}

func TestPlacesSurviveARestartAndAreGivenBackOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "popcan.db")
	e := open(t, path)
	e.global.SMS.Day = new(2)
	e.take(t, SMS, 1, "")
	place, _ := e.take(t, SMS, 1, "")
	_ = e.st.Close()
	e = open(t, path)
	e.global.SMS.Day = new(2)
	if _, stop := e.take(t, SMS, 1, ""); stop == nil {
		t.Fatal("a restart gave a fresh allowance")
	}
	for range 2 {
		if err := e.Release(t.Context(), place); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.Release(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	e.take(t, SMS, 1, "")
	if _, stop := e.take(t, SMS, 1, ""); stop == nil {
		t.Fatal("one place was given back twice")
	}
}

func TestLimitsOfADeletedTaskHoldForAWhile(t *testing.T) {
	e := open(t, ":memory:")
	ctx := t.Context()
	set := SendLimitSet{SMS: SendLimits{Day: new(0)}, Mail: SendLimits{Month: new(7)}}
	if err := e.SetTask(ctx, "task_a", set); err != nil {
		t.Fatal(err)
	}
	if all, err := e.Tasks(ctx); err != nil || !all["task_a"].Equal(set) {
		t.Fatal(all, err)
	}
	if err := e.TaskGone(ctx, "task_a"); err != nil {
		t.Fatal(err)
	}
	if all, _ := e.Tasks(ctx); len(all) != 0 {
		t.Fatal(all)
	}
	if _, stop := e.take(t, SMS, 1, "task_a"); stop == nil {
		t.Fatal("deleting the task lifted its limit")
	}
	*e.now = e.now.Add(keep + time.Hour)
	e.take(t, SMS, 1, "")
	if l, err := e.Task(ctx, "task_a"); err != nil || !l.Empty() {
		t.Fatal("kept for ever", l, err)
	}
	if err := e.SetTask(ctx, "task_b", set); err != nil {
		t.Fatal(err)
	}
	if err := e.SetTask(ctx, "task_b", SendLimitSet{}); err != nil {
		t.Fatal(err)
	}
	if l, _ := e.Task(ctx, "task_b"); !l.Empty() {
		t.Fatal(l)
	}
	for _, bad := range []SendLimitSet{{SMS: SendLimits{Day: new(-1)}}, {Mail: SendLimits{Week: new(Max + 1)}}} {
		if e.SetTask(ctx, "task_c", bad) == nil {
			t.Error("took", bad)
		}
	}
}

func TestNothingPassesWhenItCannotBeCounted(t *testing.T) {
	e := open(t, ":memory:")
	if err := e.st.Q.SendTaskPut(t.Context(), db.SendTaskPutParams{Task: "task_a", Limits: "{"}); err != nil {
		t.Fatal(err)
	}
	if place, _, err := e.Take(t.Context(), SMS, 1, "task_a"); err == nil || place != "" {
		t.Fatal("broken limits let a message go")
	}
	_ = e.st.Close()
	if place, _, err := e.Take(t.Context(), SMS, 1, ""); err == nil || place != "" {
		t.Fatal("a closed store let a message go")
	}
}

func TestRaises(t *testing.T) {
	base := SendLimitSet{SMS: SendLimits{Day: new(5)}}
	for name, tc := range map[string]struct {
		next SendLimitSet
		want bool
	}{
		"same":               {SendLimitSet{SMS: SendLimits{Day: new(5)}}, false},
		"lower":              {SendLimitSet{SMS: SendLimits{Day: new(4)}}, false},
		"higher":             {SendLimitSet{SMS: SendLimits{Day: new(6)}}, true},
		"dropped":            {SendLimitSet{}, true},
		"moved":              {SendLimitSet{SMS: SendLimits{Week: new(1)}}, true},
		"one more":           {SendLimitSet{SMS: SendLimits{Day: new(5), Month: new(9)}}, false},
		"the other channel":  {SendLimitSet{Mail: SendLimits{Day: new(5)}}, true},
		"lower and one more": {SendLimitSet{SMS: SendLimits{Day: new(0)}, Mail: SendLimits{Day: new(0)}}, false},
	} {
		if got := base.Raises(tc.next); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestFromSettings(t *testing.T) {
	m := map[string]string{"approvals.smsDay": "5", "approvals.smsMonth": "0", "approvals.mailWeek": "lots"}
	s := FromSettings(func(k string) string { return m[k] })
	if *s.SMS.Day != 5 || s.SMS.Week != nil || *s.SMS.Month != 0 || s.Mail.Day != nil || *s.Mail.Week != 0 {
		t.Fatalf("%+v", s)
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"", "0", "5", "-1", "+5", "05", "100000", "100001", "1e3", " 5", "٥"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, err := Parse(s)
		switch {
		case err != nil && v != nil:
			t.Fatal("a value with an error")
		case err == nil && v == nil && s != "":
			t.Fatalf("%q means no limit", s)
		case v != nil && (*v < 0 || *v > Max || strconv.Itoa(*v) != s):
			t.Fatalf("%q became %d", s, *v)
		}
	})
}

func TestAClockSetBackFreesPlacesAfterAWindow(t *testing.T) {
	e := open(t, ":memory:")
	e.global.SMS.Day = new(1)
	real := *e.now
	*e.now = real.Add(400 * 24 * time.Hour)
	e.take(t, SMS, 1, "")
	*e.now = real
	if _, stop := e.take(t, SMS, 1, ""); stop == nil {
		t.Fatal("setting the clock back gave a fresh allowance")
	}
	*e.now = real.Add(25 * time.Hour)
	if _, stop := e.take(t, SMS, 1, ""); stop != nil {
		t.Fatalf("a message of a wrong clock blocks for a year: %+v", stop)
	}
}
