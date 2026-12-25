package skills

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/scripthost"
)

type watchedScreen struct {
	agenttools.Devices
	mu      sync.Mutex
	text    string
	reads   int
	watches int
	stops   int
	refuse  bool
	changed chan struct{}
}

func (w *watchedScreen) UITree(context.Context, int) (agenttools.UINode, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.reads++
	return agenttools.UINode{Children: []agenttools.UINode{{Package: "com.example.shop", Text: w.text}}}, nil
}

func (w *watchedScreen) WatchScreen(context.Context, int) (<-chan struct{}, func(), error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.refuse {
		return nil, nil, agenttools.ErrUnavailable
	}
	w.watches++
	return w.changed, func() { w.mu.Lock(); w.stops++; w.mu.Unlock() }, nil
}

func (w *watchedScreen) show(text string, tell bool) {
	w.mu.Lock()
	w.text = text
	w.mu.Unlock()
	if tell {
		w.changed <- struct{}{}
	}
}

func TestACheckpointWaitsForTheChangeOfTheScreen(t *testing.T) {
	t.Parallel()
	const paid = `{"ui":{"text":"Paid"},"timeoutMs":10000}`
	for name, tc := range map[string]struct {
		opts   string
		before string
		script func(w *watchedScreen)
		passed bool
		after  time.Duration
		reads  int
		stops  int
	}{
		"it is there already":          {opts: paid, before: "Paid", passed: true, reads: 1},
		"it comes with an event":       {opts: paid, script: func(w *watchedScreen) { time.Sleep(400 * time.Millisecond); w.show("Paid", true) }, passed: true, after: 400 * time.Millisecond, reads: 3, stops: 1},
		"it comes without an event":    {opts: paid, script: func(w *watchedScreen) { time.Sleep(2500 * time.Millisecond); w.show("Paid", false) }, passed: true, after: 3 * time.Second, reads: 5, stops: 1},
		"it never comes":               {opts: paid, after: 10 * time.Second, reads: 12, stops: 1},
		"the phone goes away":          {opts: paid, script: func(w *watchedScreen) { close(w.changed); time.Sleep(600 * time.Millisecond); w.show("Paid", false) }, passed: true, after: 750 * time.Millisecond, reads: 6, stops: 1},
		"the phone tells of no change": {opts: paid, script: func(w *watchedScreen) { time.Sleep(600 * time.Millisecond); w.show("Paid", false) }, passed: true, after: 750 * time.Millisecond, reads: 4},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := &watchedScreen{text: tc.before, changed: make(chan struct{}, 1), refuse: name == "the phone tells of no change"}
				if tc.script != nil {
					go tc.script(w)
				}
				k := checker{devices: w, granted: []string{"devices"}}
				_, fail, after, err := k.evaluate(t.Context(), scripthost.Checkpoint{Name: "paid", Opts: json.RawMessage(tc.opts)}, 0)
				if err != nil || (fail == nil) != tc.passed {
					t.Fatalf("%+v %v", fail, err)
				}
				if after != tc.after || w.reads != tc.reads || w.stops != tc.stops {
					t.Fatalf("answered after %v with %d reads and %d stops, want %v, %d and %d", after, w.reads, w.stops, tc.after, tc.reads, tc.stops)
				}
			})
		})
	}
}

type waitingPage struct {
	agenttools.WebContent
	since time.Time
}

func (p waitingPage) Page(context.Context, int, agenttools.PageOptions) (agenttools.Page, error) {
	if time.Since(p.since) < 2100*time.Millisecond {
		return agenttools.Page{}, nil
	}
	return agenttools.Page{Text: "Thank you"}, nil
}

func TestACheckpointReadsTheScreenAgainWhenTheRestCameTrue(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := &watchedScreen{text: "Paid", changed: make(chan struct{}, 1)}
		k := checker{devices: w, web: waitingPage{since: time.Now()}, granted: []string{"devices", "web"}}
		go func() { time.Sleep(2050 * time.Millisecond); w.show("Paid", false) }()
		res, fail, after, err := k.evaluate(t.Context(), scripthost.Checkpoint{Name: "paid", Opts: json.RawMessage(`{"ui":{"text":"Paid"},"page":{"text":"thank you"}}`)}, 0)
		if err != nil || fail != nil || res.Node == nil || res.Page == nil || after != 2250*time.Millisecond {
			t.Fatalf("%+v %+v after %v, %v", res, fail, after, err)
		}
		if w.reads != 5 {
			t.Fatalf("%d reads of the screen in %v", w.reads, after)
		}
	})
}
