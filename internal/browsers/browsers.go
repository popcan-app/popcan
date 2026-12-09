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
	DefaultMaxDevices  = 64
	DefaultMaxDisplays = 16
	MaxReopens         = 3
	ReopenWindow       = time.Minute
	callWait           = 30 * time.Second
)

type Fleet interface {
	Do(ctx context.Context, id string, f func(*deviceapi.Client) error) error
	Subscribe(ctx context.Context, id string) (<-chan deviceapi.Event, func(), error)
}

type Options struct {
	Fleet       Fleet
	Now         func() time.Time
	Log         *slog.Logger
	MaxDevices  int
	MaxDisplays int
}

type Window struct {
	Display int
	URL     string
	TaskID  int
}

type window struct {
	url     string
	task    int
	reopens []time.Time
}

type Watcher struct {
	o      Options
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	watched map[string]func()
	windows map[string]map[int]*window
}

func New(o Options) *Watcher {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.MaxDevices <= 0 {
		o.MaxDevices = DefaultMaxDevices
	}
	if o.MaxDisplays <= 0 {
		o.MaxDisplays = DefaultMaxDisplays
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Watcher{o: o, ctx: ctx, cancel: cancel, watched: map[string]func(){}, windows: map[string]map[int]*window{}}
}

func ValidURL(raw string) bool {
	return raw != "about:blank" && agenttools.ValidNavigateURL(raw)
}

func (w *Watcher) OpenWindow(ctx context.Context, device string, display int, url string, newWindow bool) (deviceapi.BrowserWindow, bool, error) {
	if !ValidURL(url) || display < 0 || display > deviceapi.MaxDisplayID {
		return deviceapi.BrowserWindow{}, false, deviceapi.ErrInvalid
	}
	watched := w.watch(ctx, device)
	var bw deviceapi.BrowserWindow
	err := w.o.Fleet.Do(ctx, device, func(c *deviceapi.Client) error {
		var err error
		bw, err = c.OpenBrowser(ctx, display, url, newWindow)
		return err
	})
	if err != nil {
		return deviceapi.BrowserWindow{}, false, err
	}
	return bw, watched && w.remember(device, display, url, bw.TaskID), nil
}

func (w *Watcher) CloseWindow(ctx context.Context, device string, display int) error {
	if display < 0 || display > deviceapi.MaxDisplayID {
		return deviceapi.ErrInvalid
	}
	w.forget(device, display)
	return w.o.Fleet.Do(ctx, device, func(c *deviceapi.Client) error { return c.CloseBrowser(ctx, display) })
}

func (w *Watcher) Windows(device string) []Window {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := []Window{}
	for _, d := range slices.Sorted(maps.Keys(w.windows[device])) {
		x := w.windows[device][d]
		out = append(out, Window{Display: d, URL: x.url, TaskID: x.task})
	}
	return out
}

func (w *Watcher) Close() error {
	w.cancel()
	w.mu.Lock()
	stops := slices.Collect(maps.Values(w.watched))
	w.mu.Unlock()
	for _, stop := range stops {
		stop()
	}
	w.wg.Wait()
	return nil
}

func (w *Watcher) watch(ctx context.Context, device string) bool {
	w.mu.Lock()
	if _, ok := w.watched[device]; ok {
		w.mu.Unlock()
		return true
	}
	if len(w.watched) >= w.o.MaxDevices || w.ctx.Err() != nil {
		w.mu.Unlock()
		return false
	}
	w.watched[device] = func() {}
	w.mu.Unlock()
	ch, stop, err := w.o.Fleet.Subscribe(ctx, device)
	if err != nil {
		w.mu.Lock()
		delete(w.watched, device)
		w.mu.Unlock()
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ctx.Err() != nil {
		delete(w.watched, device)
		stop()
		return false
	}
	w.watched[device] = stop
	w.wg.Go(func() { w.listen(device, ch, stop) })
	return true
}

func (w *Watcher) listen(device string, ch <-chan deviceapi.Event, stop func()) {
	defer func() {
		stop()
		w.mu.Lock()
		delete(w.watched, device)
		delete(w.windows, device)
		w.mu.Unlock()
	}()
	for ev := range ch {
		w.handle(device, ev)
	}
}

func (w *Watcher) handle(device string, ev deviceapi.Event) {
	defer func() {
		if recover() != nil {
			w.o.Log.Warn("browser event handler failed", "device", device)
		}
	}()
	switch ev.Name {
	case fleet.EventReconnected:
		w.mu.Lock()
		delete(w.windows, device)
		w.mu.Unlock()
	case deviceapi.EventBrowserClosed:
		b, err := deviceapi.DecodeBrowserClosed(ev.Data)
		if err != nil {
			return
		}
		if b.Reason == "closed" {
			w.forget(device, b.Display)
			return
		}
		w.reopen(device, b.Display)
	}
}

func (w *Watcher) reopen(device string, display int) {
	now := w.o.Now()
	w.mu.Lock()
	x, ok := w.windows[device][display]
	if !ok {
		w.mu.Unlock()
		return
	}
	x.reopens = slices.DeleteFunc(x.reopens, func(t time.Time) bool { return now.Sub(t) >= ReopenWindow })
	if len(x.reopens) >= MaxReopens {
		delete(w.windows[device], display)
		w.mu.Unlock()
		w.o.Log.Warn("browser window kept closing; not reopened", "device", device, "display", display)
		return
	}
	x.reopens = append(x.reopens, now)
	url := x.url
	w.mu.Unlock()
	ctx, cancel := context.WithTimeout(w.ctx, callWait)
	defer cancel()
	var bw deviceapi.BrowserWindow
	err := w.o.Fleet.Do(ctx, device, func(c *deviceapi.Client) error {
		var err error
		bw, err = c.OpenBrowser(ctx, display, url, false)
		return err
	})
	w.mu.Lock()
	defer w.mu.Unlock()
	cur, ok := w.windows[device][display]
	if !ok || cur != x {
		return
	}
	if err != nil {
		delete(w.windows[device], display)
		w.o.Log.Warn("browser window not reopened", "device", device, "display", display)
		return
	}
	x.task = bw.TaskID
}

func (w *Watcher) remember(device string, display int, url string, task int) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.watched[device]; !ok {
		return false
	}
	m := w.windows[device]
	if m == nil {
		m = map[int]*window{}
		w.windows[device] = m
	}
	if _, ok := m[display]; !ok && len(m) >= w.o.MaxDisplays {
		return false
	}
	m[display] = &window{url: url, task: task}
	return true
}

func (w *Watcher) forget(device string, display int) {
	w.mu.Lock()
	delete(w.windows[device], display)
	w.mu.Unlock()
}
