package devicesapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fixes"
	"github.com/popcan-app/popcan/internal/mirror"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	scopeA11y       = "devices.a11y"
	maxA11yIn       = 70 << 10
	a11yGap         = 300 * time.Millisecond
	a11yDriverEvery = 2 * time.Second
	a11yLabelsEvery = time.Minute
	a11yResubscribe = time.Second
	a11yRenewMin    = time.Second
	a11yRenewMax    = 10 * time.Second
	a11yRetry       = 5 * time.Second
	keyEnter        = 66
)

var a11yGlobals = []string{"back", "home", "recents", "notifications"}

// A11yIn is a message of the panel on the accessibility socket.
type A11yIn struct {
	Type     string         `json:"type"`
	Seq      int            `json:"seq"`
	ID       string         `json:"id"`
	Role     string         `json:"role"`
	Name     string         `json:"name"`
	Action   string         `json:"action"`
	Text     string         `json:"text"`
	Value    *float64       `json:"value"`
	CustomID *int           `json:"customId"`
	Focused  bool           `json:"focused"`
	Gesture  *fixes.Gesture `json:"gesture"`
}

var mirrorActions = []string{"click", "setText", "commit", "setProgress", "focus", "custom", "longClick", "expand", "collapse", "dismiss", "copy", "cut", "paste", "scrollForward", "scrollBackward"}

func DecodeA11yIn(b []byte) (A11yIn, error) {
	var m A11yIn
	if len(b) > maxA11yIn || json.Unmarshal(b, &m) != nil || m.Seq < 0 {
		return A11yIn{}, errInvalidA11y
	}
	switch m.Type {
	case "presence", "recognize":
	case "gesture":
		if m.Gesture == nil {
			return A11yIn{}, errInvalidA11y
		}
		if _, err := fixes.Check(fixes.Fix{Package: "a.b", Kind: fixes.Command, Phrase: "x", Gesture: m.Gesture}); err != nil {
			return A11yIn{}, errInvalidA11y
		}
	case "global":
		if !slices.Contains(a11yGlobals, m.Action) {
			return A11yIn{}, errInvalidA11y
		}
	case "act":
		if m.ID == "" || len(m.ID) > 256 || len(m.Role) > 32 || len(m.Name) > 4096 || !slices.Contains(mirrorActions, m.Action) ||
			len(m.Text) > 65536 || !utf8.ValidString(m.Text) || !utf8.ValidString(m.Name) {
			return A11yIn{}, errInvalidA11y
		}
		if (m.Action == "setProgress") != (m.Value != nil) || (m.Action == "custom") != (m.CustomID != nil) {
			return A11yIn{}, errInvalidA11y
		}
	default:
		return A11yIn{}, errInvalidA11y
	}
	return m, nil
}

type a11yError string

func (e a11yError) Error() string { return string(e) }

const (
	errInvalidA11y = a11yError("bad_input")
	errReadOnly    = a11yError("read_only")
	errStale       = a11yError("stale")
	errGone        = a11yError("not_found")
	errUnsupported = a11yError("unsupported")
	errRejected    = a11yError("rejected")
)

type a11yScreen struct {
	Type      string               `json:"type"`
	Source    string               `json:"source"`
	Windows   []mirror.Window      `json:"windows"`
	Truncated bool                 `json:"truncated,omitempty"`
	Paused    string               `json:"paused,omitempty"`
	App       string               `json:"app,omitempty"`
	Package   string               `json:"package,omitempty"`
	Commands  []fixes.VoiceCommand `json:"commands,omitempty"`
}

type a11yState struct {
	Type          string `json:"type"`
	Source        string `json:"source"`
	ReadOnly      bool   `json:"readOnly"`
	Agent         string `json:"agent,omitempty"`
	Notifications bool   `json:"notifications,omitempty"`
}

type a11yNote struct {
	Type       string `json:"type"`
	Seq        int    `json:"seq,omitempty"`
	Code       string `json:"code,omitempty"`
	ID         string `json:"id,omitempty"`
	Text       string `json:"text,omitempty"`
	Politeness string `json:"politeness,omitempty"`
}

type a11ySession struct {
	h       *Handler
	ws      *websocket.Conn
	c       *deviceapi.Client
	display int
	bridge  bool
	mask    *signin.Mask
	owner   bool
	dirty   chan struct{}

	mu     sync.Mutex
	screen mirror.Screen
	state  *mirror.Bridge
	labels map[string]string
	asked  time.Time
	cmds   []fixes.VoiceCommand
	synth  *synthetic

	versions    map[string]int64
	versioned   time.Time
	recognizing atomic.Bool
	agent       string
	held        bool
	off         bool
	sent        []byte
	stop        func()
	lease       time.Duration
}

func (h *Handler) a11y(w http.ResponseWriter, r *http.Request) {
	display, err := strconv.Atoi(r.PathValue("display"))
	if err != nil || display < 0 || display > deviceapi.MaxDisplayID {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if h.a11yOn != nil && !h.a11yOn(r.Context()) {
		http.Error(w, "accessibility mode is off", http.StatusConflict)
		return
	}
	if !h.streams.try() {
		http.Error(w, "too many streams", http.StatusServiceUnavailable)
		return
	}
	defer h.streams.done()
	client, release, err := h.m.Acquire(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	defer release()
	events, unsubscribe, err := h.m.Subscribe(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	defer unsubscribe()
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(maxA11yIn)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	p, _ := api.PrincipalFrom(ctx)
	s := &a11ySession{h: h, ws: ws, c: client, display: display, bridge: client.Hello().Has(deviceapi.FeatureUIBridge), mask: h.hidden(ctx), owner: p.Kind == "owner", dirty: make(chan struct{}, 1), state: mirror.NewBridge(display)}
	defer s.away()
	if s.bridge {
		if s.lease = h.subscribeUI(ctx, client, display, true); s.lease == 0 && h.unread(ctx) {
			s.lease = 3 * a11yRetry
		}
		defer h.subscribeUI(context.WithoutCancel(ctx), client, display, false)
	} else {
		_ = client.UIWatch(ctx)
	}
	acts := make(chan A11yIn, 8)
	go func() {
		defer cancel()
		s.read(ctx, acts)
	}()
	go s.run(ctx, acts)
	s.loop(ctx, events)
	_ = ws.Close(websocket.StatusNormalClosure, "")
}

func (h *Handler) subscribeUI(ctx context.Context, c *deviceapi.Client, display int, on bool) time.Duration {
	h.a11yMu.Lock()
	n := h.a11ySubs[display]
	switch {
	case on:
		h.a11ySubs[display] = n + 1
	case n <= 1:
		delete(h.a11ySubs, display)
	default:
		h.a11ySubs[display] = n - 1
	}
	h.a11yMu.Unlock()
	if !on && n > 1 {
		return 0
	}
	cctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	out, _ := c.UISubscribe(cctx, display, on || n > 1, 200)
	return time.Duration(out.LeaseMs) * time.Millisecond
}

func (h *Handler) unread(ctx context.Context) bool {
	return h.readingOff != nil && h.readingOff(ctx)
}

func renewEvery(lease time.Duration) time.Duration {
	if lease <= 0 {
		return 0
	}
	return min(max(lease/3, a11yRenewMin), a11yRenewMax)
}

func (s *a11ySession) source() string {
	if s.bridge {
		return "bridge"
	}
	return "tree"
}

func (s *a11ySession) read(ctx context.Context, acts chan<- A11yIn) {
	for {
		typ, b, err := s.ws.Read(ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageText {
			continue
		}
		m, err := DecodeA11yIn(b)
		if err != nil {
			_ = writeJSON(ctx, s.ws, a11yNote{Type: "error", Code: string(errInvalidA11y)})
			continue
		}
		if m.Type == "presence" {
			s.presence(m.Focused)
			continue
		}
		select {
		case acts <- m:
		default:
			_ = writeJSON(ctx, s.ws, a11yNote{Type: "error", Seq: m.Seq, Code: "busy"})
		}
	}
}

func (s *a11ySession) presence(focused bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !focused {
		if s.stop != nil {
			s.stop()
			s.stop = nil
		}
		return
	}
	if s.stop == nil {
		s.stop = s.h.m.WatchDisplay(s.display)
	}
	if s.h.present != nil {
		s.h.present(s.display)
	}
}

func (s *a11ySession) away() { s.presence(false) }

func (s *a11ySession) run(ctx context.Context, acts <-chan A11yIn) {
	for {
		select {
		case <-ctx.Done():
			return
		case m := <-acts:
			if m.Type == "recognize" {
				go func() {
					note := a11yNote{Type: "done", Seq: m.Seq}
					if err := s.recognize(ctx); err != nil {
						note = a11yNote{Type: "error", Seq: m.Seq, Code: a11yCode(err)}
					}
					_ = writeJSON(ctx, s.ws, note)
				}()
				continue
			}
			err := s.act(ctx, m)
			note := a11yNote{Type: "done", Seq: m.Seq}
			if err != nil {
				note = a11yNote{Type: "error", Seq: m.Seq, Code: a11yCode(err)}
			}
			_ = writeJSON(ctx, s.ws, note)
		}
	}
}

func a11yCode(err error) string {
	if e, ok := errors.AsType[a11yError](err); ok {
		return string(e)
	}
	if code := deviceapi.Code(err); code != "" {
		return code
	}
	return "failed"
}

func (s *a11ySession) act(ctx context.Context, m A11yIn) error {
	if _, held := s.holder(); held {
		return errReadOnly
	}
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	if s.h.touch != nil && s.h.touch(ctx, s.display, m.Action == "setText" || m.Action == "commit") != nil {
		return errRejected
	}
	s.h.m.Touch()
	if m.Type == "gesture" {
		return s.gesture(ctx, *m.Gesture)
	}
	if m.Type == "global" {
		if s.bridge {
			_, err := s.c.UIGlobal(ctx, m.Action, s.display)
			return err
		}
		return s.c.Key(ctx, s.display, map[string]int{"back": 4, "home": 3, "recents": 187, "notifications": 83}[m.Action], 0, false)
	}
	n, err := s.check(ctx, m)
	if err != nil {
		return err
	}
	if n.Origin == mirror.OriginSynthetic {
		return s.actSynthetic(ctx, m, n)
	}
	if strings.HasPrefix(n.ID, "g:") {
		return errUnsupported
	}
	a := deviceapi.BridgeAct{Action: m.Action}
	if s.bridge {
		a.NodeID = m.ID
	} else {
		a.Ref = m.ID
	}
	switch m.Action {
	case "setText":
		a.Value = m.Text
	case "commit":
		if !s.bridge {
			return s.c.Key(ctx, s.display, keyEnter, 0, false)
		}
		a.Action = "imeEnter"
	case "focus":
		if !s.bridge {
			return nil
		}
		a.Action = "accessibilityFocus"
		if _, err := s.c.BridgeAct(ctx, a); err != nil {
			return err
		}
		a.Action = "showOnScreen"
		_, _ = s.c.BridgeAct(ctx, a)
		return nil
	case "setProgress":
		a.Progress = m.Value
	case "custom":
		a.CustomID = m.CustomID
	case "expand", "collapse", "dismiss", "copy", "cut", "paste":
	}
	if !s.bridge && !slices.Contains([]string{"click", "longClick", "setText", "scrollForward", "scrollBackward"}, a.Action) {
		return errUnsupported
	}
	_, err = s.c.BridgeAct(ctx, a)
	return err
}

// check refuses an act on an element that is no longer what the panel showed.
func (s *a11ySession) check(ctx context.Context, m A11yIn) (mirror.Node, error) {
	var screen mirror.Screen
	if s.bridge {
		s.mu.Lock()
		screen = s.screen
		s.mu.Unlock()
	} else {
		t, err := s.c.Tree(ctx, &s.display, true)
		if err != nil {
			return mirror.Node{}, err
		}
		screen, _ = s.build(ctx, func(l mirror.Labels, ex mirror.Excluded) mirror.Screen {
			return mirror.FromTree(s.mask.Tree(t), s.display, l, ex)
		})
	}
	if screen.Paused != "" {
		return mirror.Node{}, errReadOnly
	}
	n, ok := screen.Find(m.ID)
	switch {
	case !ok:
		return mirror.Node{}, errGone
	case !mirror.Same(n, mirror.Expect{Role: m.Role, Name: m.Name}):
		return mirror.Node{}, errStale
	case n.Disabled && m.Action != "focus":
		return mirror.Node{}, errRejected
	}
	return n, nil
}

func (s *a11ySession) holder() (string, bool) {
	if s.h.holder == nil {
		return "", false
	}
	return s.h.holder(s.display)
}

func (s *a11ySession) build(ctx context.Context, f func(mirror.Labels, mirror.Excluded) mirror.Screen) (mirror.Screen, []fixes.VoiceCommand) {
	excluded := map[string]bool{}
	if s.h.excluded != nil {
		for _, p := range s.h.excluded(ctx) {
			excluded[p] = true
		}
	}
	out := f(s.label(ctx), func(p string) bool { return excluded[p] })
	cmds := s.repair(ctx, &out)
	if s.mask.Active() {
		maskScreen(s.mask, out.Windows)
		for i := range cmds {
			cmds[i].Name = maskField(s.mask, cmds[i].Name)
		}
	}
	return out, cmds
}

func (s *a11ySession) label(ctx context.Context) mirror.Labels {
	return func(pkg string) string {
		s.mu.Lock()
		l, ok := s.labels[pkg]
		stale := !ok && time.Since(s.asked) > a11yLabelsEvery
		if stale {
			s.asked = time.Now()
		}
		s.mu.Unlock()
		if !stale {
			return l
		}
		cctx, cancel := context.WithTimeout(ctx, callWait)
		apps, err := s.c.Apps(cctx, true)
		cancel()
		if err != nil {
			return ""
		}
		labels := make(map[string]string, len(apps))
		for _, a := range apps {
			labels[a.Package] = a.Label
		}
		s.mu.Lock()
		s.labels = labels
		s.mu.Unlock()
		return labels[pkg]
	}
}

func maskScreen(m *signin.Mask, ws []mirror.Window) {
	for i := range ws {
		ws[i].Title = maskField(m, ws[i].Title)
		maskNodes(m, ws[i].Nodes)
	}
}

func maskNodes(m *signin.Mask, ns []mirror.Node) {
	for i := range ns {
		n := &ns[i]
		n.Name, n.Description, n.State, n.Placeholder, n.Error = maskField(m, n.Name), maskField(m, n.Description), maskField(m, n.State), maskField(m, n.Placeholder), maskField(m, n.Error)
		if n.Role == "textbox" && n.Value != "" {
			n.Value = signin.Hidden
		}
		maskNodes(m, n.Children)
	}
}

func maskField(m *signin.Mask, s string) string {
	if s != "" && m.Exactly(s) {
		return signin.Hidden
	}
	return m.Text(s)
}

func (s *a11ySession) loop(ctx context.Context, events <-chan deviceapi.Event) {
	tick := time.NewTicker(a11yGap)
	defer tick.Stop()
	driver := time.NewTicker(a11yDriverEvery)
	defer driver.Stop()
	dirty, fetched, resubscribed, notes := true, time.Time{}, time.Time{}, false
	var renew <-chan time.Time
	if every := renewEvery(s.lease); s.bridge && every > 0 {
		t := time.NewTicker(every)
		defer t.Stop()
		renew = t.C
	}
	s.sendState(ctx, true)
	for {
		select {
		case <-ctx.Done():
			return
		case <-renew:
			cctx, cancel := context.WithTimeout(ctx, callWait)
			_, _ = s.c.UIRenew(cctx, s.display, 200)
			cancel()
		case ev, ok := <-events:
			if !ok {
				return
			}
			switch s.event(ctx, ev) {
			case eventNotifications:
				notes = true
			case eventDirty:
				dirty = true
			case eventGap:
				if time.Since(resubscribed) > a11yResubscribe {
					resubscribed = time.Now()
					cctx, cancel := context.WithTimeout(ctx, callWait)
					_, _ = s.c.UISubscribe(cctx, s.display, true, 200)
					cancel()
				}
			}
		case <-s.dirty:
			dirty = true
		case <-driver.C:
			s.sendState(ctx, false)
			if s.bridge || s.off != s.h.unread(ctx) {
				dirty = true
			}
		case <-tick.C:
			if notes {
				notes = false
				_ = writeJSON(ctx, s.ws, a11yNote{Type: "notifications"})
			}
			if !dirty || time.Since(fetched) < a11yGap {
				continue
			}
			dirty, fetched = false, time.Now()
			if !s.refresh(ctx) {
				return
			}
		}
	}
}

type eventResult int

const (
	eventNone eventResult = iota
	eventDirty
	eventGap
	eventNotifications
)

func (s *a11ySession) event(ctx context.Context, ev deviceapi.Event) eventResult {
	switch ev.Name {
	case "notification.posted", "notification.removed":
		return eventNotifications
	case deviceapi.EventUIChanged:
		if u, err := deviceapi.DecodeUIChanged(ev.Data); err == nil && u.Display == s.display && !s.bridge {
			return eventDirty
		}
	case deviceapi.EventUISnapshot:
		if snap, err := deviceapi.DecodeUISnapshot(ev.Data); err == nil && snap.Display == s.display && s.bridge {
			s.mu.Lock()
			s.state.Snapshot(snap)
			s.mu.Unlock()
			return eventDirty
		}
	case deviceapi.EventUIDelta:
		if d, err := deviceapi.DecodeUIDelta(ev.Data); err == nil && d.Display == s.display && s.bridge {
			s.mu.Lock()
			ok := s.state.Delta(d)
			s.mu.Unlock()
			if !ok {
				return eventGap
			}
			return eventDirty
		}
	case deviceapi.EventUIAnnounce:
		if a, err := deviceapi.DecodeUIAnnounce(ev.Data); err == nil && a.Display == s.display && !s.excludedNow(ctx, a.Package) {
			s.say(ctx, a.Text, a.Politeness)
		}
	case deviceapi.EventUIPaneTitle:
		if p, err := deviceapi.DecodeUIPaneTitle(ev.Data); err == nil && p.Display == s.display && p.Change != "disappeared" && !s.excludedNow(ctx, p.Package) {
			s.say(ctx, p.Title, "polite")
		}
	case deviceapi.EventUIFocus:
		if f, err := deviceapi.DecodeUIFocus(ev.Data); err == nil && f.Display == s.display {
			_ = writeJSON(ctx, s.ws, a11yNote{Type: "focus", ID: f.NodeID})
		}
	}
	return eventNone
}

func (s *a11ySession) excludedNow(ctx context.Context, pkg string) bool {
	s.mu.Lock()
	paused := s.screen.Paused != ""
	s.mu.Unlock()
	return paused || (pkg != "" && s.h.excluded != nil && slices.Contains(s.h.excluded(ctx), pkg))
}

func (s *a11ySession) say(ctx context.Context, text, politeness string) {
	text = textcap.Line(text, 500)
	if text == "" {
		return
	}
	if s.mask.Active() {
		text = maskField(s.mask, text)
	}
	_ = writeJSON(ctx, s.ws, a11yNote{Type: "announce", Text: text, Politeness: politeness})
}

func (s *a11ySession) refresh(ctx context.Context) bool {
	var screen mirror.Screen
	var cmds []fixes.VoiceCommand
	if s.off = s.h.unread(ctx); s.off {
		return s.send(ctx, mirror.Screen{Windows: []mirror.Window{}, Paused: "off"}, nil)
	}
	if s.bridge {
		s.mu.Lock()
		ready := s.state.Ready()
		s.mu.Unlock()
		if !ready {
			return true
		}
		s.mu.Lock()
		pkgs := s.state.Packages()
		s.mu.Unlock()
		label := s.label(ctx)
		for _, p := range pkgs {
			label(p)
		}
		screen, cmds = s.build(ctx, func(_ mirror.Labels, ex mirror.Excluded) mirror.Screen {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.state.Screen(func(p string) string { return s.labels[p] }, ex)
		})
	} else {
		cctx, cancel := context.WithTimeout(ctx, callWait)
		t, err := s.c.Tree(cctx, &s.display, true)
		cancel()
		if err != nil {
			return s.c.Err() == nil
		}
		screen, cmds = s.build(ctx, func(l mirror.Labels, ex mirror.Excluded) mirror.Screen {
			return mirror.FromTree(s.mask.Tree(t), s.display, l, ex)
		})
	}
	ok := s.send(ctx, screen, cmds)
	if ok {
		s.guess(ctx, screen)
	}
	return ok
}

func (s *a11ySession) send(ctx context.Context, screen mirror.Screen, cmds []fixes.VoiceCommand) bool {
	msg := a11yScreen{Type: "screen", Source: s.source(), Windows: screen.Windows, Truncated: screen.Truncated, Paused: screen.Paused, Commands: cmds}
	if screen.Paused == "" {
		msg.Package = screen.Package
	}
	if screen.Paused != "" && screen.Package != "" {
		msg.App = screen.Package
		if l := textcap.Line(s.label(ctx)(screen.Package), 200); l != "" {
			msg.App = l
		}
	}
	b, err := json.Marshal(msg)
	if err != nil {
		return false
	}
	s.mu.Lock()
	s.screen, s.cmds = screen, cmds
	same := slices.Equal(b, s.sent)
	if !same {
		s.sent = b
	}
	s.mu.Unlock()
	if same {
		return true
	}
	wctx, cancel := context.WithTimeout(ctx, frameWait)
	defer cancel()
	return s.ws.Write(wctx, websocket.MessageText, b) == nil
}

func (s *a11ySession) sendState(ctx context.Context, always bool) {
	agent, held := s.holder()
	s.mu.Lock()
	changed := agent != s.agent || held != s.held
	s.agent, s.held = agent, held
	s.mu.Unlock()
	if changed || always {
		_ = writeJSON(ctx, s.ws, a11yState{Type: "state", Source: s.source(), ReadOnly: held, Agent: textcap.Line(agent, 200), Notifications: s.c.Hello().Has("notifications")})
	}
}
