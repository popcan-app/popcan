package browsers

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
)

const (
	DefaultMaxDisplays = 16
	MaxReopens         = 3
	ReopenWindow       = time.Minute
	callWait           = 30 * time.Second
)

type Fleet interface {
	Do(ctx context.Context, f func(*deviceapi.Client) error) error
	Subscribe(ctx context.Context) (<-chan deviceapi.Event, func(), error)
}

type Options struct {
	Fleet       Fleet
	Now         func() time.Time
	Log         *slog.Logger
	MaxDisplays int
}

type Window struct {
	Display int
	URL     string
	Slot    string
	TaskID  int
}

type window struct {
	url     string
	slot    string
	task    int
	reopens []time.Time
}

type Watcher struct {
	o      Options
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	watched bool
	stop    func()
	windows map[int]*window
}

func New(o Options) *Watcher {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.MaxDisplays <= 0 {
		o.MaxDisplays = DefaultMaxDisplays
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Watcher{o: o, ctx: ctx, cancel: cancel, windows: map[int]*window{}}
}

func ValidURL(raw string) bool {
	return raw != "about:blank" && agenttools.ValidNavigateURL(raw)
}

func (w *Watcher) OpenWindow(ctx context.Context, display int, url string, newWindow bool, slot ...string) (deviceapi.BrowserWindow, bool, error) {
	var wantSlot string
	if len(slot) > 0 {
		wantSlot = slot[0]
	}
	if !ValidURL(url) || display < 0 || display > deviceapi.MaxDisplayID || (wantSlot != "" && !deviceapi.ValidBrowserSlot(wantSlot)) {
		return deviceapi.BrowserWindow{}, false, deviceapi.ErrInvalid
	}
	watched := w.watch(ctx)
	var bw deviceapi.BrowserWindow
	err := w.o.Fleet.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		bw, err = c.OpenBrowser(ctx, display, url, newWindow, wantSlot)
		return err
	})
	if err != nil {
		return deviceapi.BrowserWindow{}, false, err
	}
	return bw, watched && w.remember(display, url, wantSlot, bw.TaskID), nil
}

func (w *Watcher) CloseWindow(ctx context.Context, display int) error {
	if display < 0 || display > deviceapi.MaxDisplayID {
		return deviceapi.ErrInvalid
	}
	w.forget(display)
	return w.o.Fleet.Do(ctx, func(c *deviceapi.Client) error { return c.CloseBrowser(ctx, display) })
}

func (w *Watcher) Windows() []Window {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := []Window{}
	for _, d := range slices.Sorted(maps.Keys(w.windows)) {
		x := w.windows[d]
		out = append(out, Window{Display: d, URL: x.url, Slot: x.slot, TaskID: x.task})
	}
	return out
}

func (w *Watcher) Close() error {
	w.cancel()
	w.mu.Lock()
	stop := w.stop
	w.mu.Unlock()
	if stop != nil {
		stop()
	}
	w.wg.Wait()
	return nil
}

func (w *Watcher) watch(ctx context.Context) bool {
	w.mu.Lock()
	if w.watched {
		w.mu.Unlock()
		return true
	}
	if w.ctx.Err() != nil {
		w.mu.Unlock()
		return false
	}
	w.watched = true
	w.mu.Unlock()
	ch, stop, err := w.o.Fleet.Subscribe(ctx)
	if err != nil {
		w.mu.Lock()
		w.watched = false
		w.mu.Unlock()
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ctx.Err() != nil {
		w.watched = false
		stop()
		return false
	}
	w.stop = stop
	w.wg.Go(func() { w.listen(ch, stop) })
	return true
}

func (w *Watcher) listen(ch <-chan deviceapi.Event, stop func()) {
	defer func() {
		stop()
		w.mu.Lock()
		w.watched = false
		w.stop = nil
		clear(w.windows)
		w.mu.Unlock()
	}()
	for ev := range ch {
		w.handle(ev)
	}
}

func (w *Watcher) handle(ev deviceapi.Event) {
	defer func() {
		if recover() != nil {
			w.o.Log.Warn("browser event handler failed")
		}
	}()
	switch ev.Name {
	case fleet.EventReconnected:
		w.mu.Lock()
		clear(w.windows)
		w.mu.Unlock()
	case deviceapi.EventBrowserClosed:
		b, err := deviceapi.DecodeBrowserClosed(ev.Data)
		if err != nil {
			return
		}
		if b.Reason == "closed" {
			w.forget(b.Display)
			return
		}
		w.reopen(b.Display)
	}
}

func (w *Watcher) reopen(display int) {
	now := w.o.Now()
	w.mu.Lock()
	x, ok := w.windows[display]
	if !ok {
		w.mu.Unlock()
		return
	}
	x.reopens = slices.DeleteFunc(x.reopens, func(t time.Time) bool { return now.Sub(t) >= ReopenWindow })
	if len(x.reopens) >= MaxReopens {
		delete(w.windows, display)
		w.mu.Unlock()
		w.o.Log.Warn("browser window kept closing; not reopened", "display", display)
		return
	}
	x.reopens = append(x.reopens, now)
	url := x.url
	slot := x.slot
	w.mu.Unlock()
	ctx, cancel := context.WithTimeout(w.ctx, callWait)
	defer cancel()
	var bw deviceapi.BrowserWindow
	err := w.o.Fleet.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		bw, err = c.OpenBrowser(ctx, display, url, false, slot)
		return err
	})
	w.mu.Lock()
	defer w.mu.Unlock()
	cur, ok := w.windows[display]
	if !ok || cur != x {
		return
	}
	if err != nil {
		delete(w.windows, display)
		w.o.Log.Warn("browser window not reopened", "display", display)
		return
	}
	x.task = bw.TaskID
}

func (w *Watcher) remember(display int, url, slot string, task int) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.watched {
		return false
	}
	if _, ok := w.windows[display]; !ok && len(w.windows) >= w.o.MaxDisplays {
		return false
	}
	w.windows[display] = &window{url: url, slot: slot, task: task}
	return true
}

func (w *Watcher) forget(display int) {
	w.mu.Lock()
	delete(w.windows, display)
	w.mu.Unlock()
}
