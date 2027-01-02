package deviceapitest

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/zlib"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

type State struct {
	Features []string
	Dexopts  int
	// DownloadsRetried are the uids of each net.downloads.retry.
	DownloadsRetried [][]int
	// BrowserFull refuses a display's first window and puts a new one's URL into the window that is there.
	BrowserFull bool
	// BrowserSessions are the browser's separate sessions; the shared one is always there.
	BrowserSessions map[string]*deviceapi.BrowserSession
	Dexopt          deviceapi.DexoptState
	Displays        []deviceapi.Display
	Windows         []deviceapi.Window
	Apps            []deviceapi.App
	AppColors       map[string]deviceapi.AppColors
	Packages        []deviceapi.Package
	Notifications   []deviceapi.Notification
	Device          deviceapi.DeviceState
	Tasks           []deviceapi.Task
	Opened          []string
	Clipboard       string
	ClipSensitive   bool
	UID             *uint32
	SocketUID       *uint32
	Ready           *bool
	Isolated        []int
	ExtraSubnets    []string
	Net             deviceapi.NetState
	NetUIDs         []deviceapi.NetUID
	NetSystem       []string
	NetAvailable    deviceapi.NetAvailable
	NetDefault      NetDefault
	NetChoices      map[string]NetChoice
	NetSubnets      []string
	CAs             []deviceapi.CACert
	MitmWindows     map[string]int64
	Visibility      map[string]deviceapi.ContactsVisibility
	Running         map[string]bool
	Frozen          map[string]bool
	// Kept is what keeps an app open against apps.close, by package, or package@user for a copy. CloseCalls are the
	// apps it was asked about.
	Kept       map[string]string
	CloseCalls []string
	// Ends are the apps that end right after their start, by package, told with the feature appEnded. An empty kind says nothing at all.
	Ends     map[string]deviceapi.AppEnded
	Profiles []deviceapi.AndroidProfile
	// StorageFails is how many starts of a profile leave it without shared storage.
	StorageFails int
	// Stopping is how often the apps of a profile are still there after its stop.
	Stopping     map[int]int
	Cleared      map[string]string
	Cameras      map[string]string
	CameraImages int
	FeedFrames   int
	// Editor is the text of the focused field, with the cursor at its end; EditorActions counts its action key.
	Editor        string
	EditorActions int
	// TextField is the only display with a focused text field, -1 for none; every display has one without it.
	TextField *int
	// AudioPCM is what @popcan.audio plays once to a pcm client before silence.
	AudioPCM []byte
	// MicrophoneBytes is the sound fed through @popcan.microphone.
	MicrophoneBytes int
	AudioPackets    int
	Suppressed      *bool
	Storage         *deviceapi.Storage
	Permissions     map[string]deviceapi.AppPermissions
	Access          map[string]deviceapi.AppAccess
	Policy          *deviceapi.PermissionPolicy
	PolicySets      int
	Logs            []deviceapi.LogEntry
	Browsers        map[int]BrowserTab
	// APKs names what an upload holds, by its SHA-256.
	APKs     map[string]deviceapi.Package
	Services ServicesState
	Store    StoreState
	// Passkeys are those the phone offers.
	Passkeys []deviceapi.Passkey
}

type PeerPipe struct {
	net.Conn
	UID *uint32
}

func (p *PeerPipe) PeerUID() (uint32, bool) {
	if p.UID == nil {
		return 0, false
	}
	return *p.UID, true
}

type Call struct {
	Method string
	// As is "agent" for a call made with ForAgent.
	As     string
	Params json.RawMessage
	after  []func()
}

func (c *Call) After(f func()) { c.after = append(c.after, f) }

type Handler func(c *Call) (any, error)

type Server struct {
	mu          sync.Mutex
	st          State
	handlers    map[string]Handler
	sockets     map[string]func(net.Conn)
	conns       map[*conn]struct{}
	calls       []string
	uploads     map[string]deviceapi.UploadEntry
	sums        map[string]string
	frame       int
	next        int
	browserTask int
	files       *storage
	apps        *appData
	book        *contactBook

	passkeyAsks map[string]bool

	netSteps  []NetStep
	afterUIDs func()
}

type conn struct {
	rwc io.ReadWriteCloser
	wmu sync.Mutex
}

func (c *conn) send(v any) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.put(v)
}

func (c *conn) put(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = c.rwc.Write(append(b, '\n'))
	return err
}

func New(st State) *Server {
	s := &Server{st: st, handlers: map[string]Handler{}, conns: map[*conn]struct{}{}, uploads: map[string]deviceapi.UploadEntry{}, sums: map[string]string{}, sockets: map[string]func(net.Conn){}, files: newStorage(), apps: newAppData(), book: newContactBook(), next: 1}
	for _, d := range st.Displays {
		s.next = max(s.next, d.ID+1)
	}
	s.builtin()
	s.fileHandlers()
	s.cameraHandlers()
	s.appDataHandlers()
	s.contactHandlers()
	s.netHandlers()
	s.logHandlers()
	s.browserHandlers()
	s.sessionHandlers()
	s.serviceHandlers()
	s.storeHandlers()
	return s
}

func Default() State {
	t := true
	uid := uint32(10026)
	return State{
		UID:       &uid,
		SocketUID: &uid,
		Ready:     &t,
		Features:  []string{"ime", "recents", "apps", "notifications", "displays", "input", "camera", "sensors", "location", "device", "ui", "browser", "packages", "isolation", "peerUid", "ready", "files", "filesSaved", "fileUsers", "appdata", "net", "dnsSteering", "caCerts", "mitmWindows"},
		Displays:  []deviceapi.Display{{ID: 0, Name: "Built-in Screen", Width: 1080, Height: 2400, DPI: 420, State: 2}},
		Windows: []deviceapi.Window{{
			WindowID: 1, Display: 0, Type: "application", Layer: 1, Bounds: []int{0, 0, 1080, 2400}, Package: "app.popcan.device", Focused: true, Active: true,
			Nodes: []deviceapi.Node{{Ref: "w1:0", Role: "group", Class: "android.widget.FrameLayout", Package: "app.popcan.device", Bounds: []int{0, 0, 1080, 2400}, Children: []deviceapi.Node{
				{Ref: "w1:0.0", Role: "button", Class: "android.widget.TextView", Name: "Notes", Text: "Notes", Package: "app.popcan.device", Bounds: []int{40, 200, 280, 440}, Clickable: true, Enabled: &t},
				{Ref: "w1:0.1", Role: "button", Class: "android.widget.TextView", Name: "Browser", Text: "Browser", Package: "app.popcan.device", Bounds: []int{300, 200, 540, 440}, Clickable: true},
			}}},
		}},
		Apps: []deviceapi.App{
			{Package: "com.example.notes", Activity: "com.example.notes.Main", Label: "Notes"},
			{Package: "org.chromium.chrome", Activity: "com.google.android.apps.chrome.Main", Label: "Chromium", System: true},
		},
		Packages: []deviceapi.Package{
			{Package: "com.example.notes", VersionName: "1.2.0", VersionCode: 120, Enabled: true, FirstInstall: 1765263600000, LastUpdate: 1765263600000},
		},
		Notifications: []deviceapi.Notification{
			{
				Key: "0|com.example.notes|1|null|10071", Package: "com.example.notes", AppLabel: "Notes", ID: 1, PostTime: 1765263600000, Title: "Reminder", Text: "Water the plants", Clearable: true, HasContentIntent: true,
				Actions: []deviceapi.NotificationAction{{Index: 0, Title: "Done"}, {Index: 1, Title: "Reply", Inputs: []deviceapi.NotificationInput{{Key: "text", Label: "Reply", FreeForm: true}}}},
			},
		},
		Device: deviceapi.DeviceState{Battery: &deviceapi.BatteryState{}, Rotation: "0", Locales: "en-US", Timezone: "UTC", Hour24: true, Wifi: true},
		Tasks:  []deviceapi.Task{{TaskID: 1, Display: 0, Package: "app.popcan.device", Top: "app.popcan.device/.HomeActivity"}},
		NetUIDs: []deviceapi.NetUID{
			{UID: 10050, Packages: []string{"com.android.systemui"}, SharedUserID: "android.uid.systemui"},
			{UID: 10071, Packages: []string{"com.example.notes"}},
			{UID: 10112, Packages: []string{"org.chromium.chrome"}},
		},
		NetAvailable: deviceapi.NetAvailable{Redirect: true, TProxy: true, IPv6: true, DNS: true},
		NetDefault:   NetDefault{Route: RouteDirect},
		NetSubnets:   []string{"169.254.0.0/16", "172.30.0.0/16"},
	}
}

// BootCA is how a device lists a CA it got in POPCAN_CA_CERTS and trusts as a system CA.
func BootCA(certPEM []byte) (deviceapi.CACert, bool) {
	blk, _ := pem.Decode(certPEM)
	if blk == nil {
		return deviceapi.CACert{}, false
	}
	sum := sha256.Sum256(blk.Bytes)
	return deviceapi.CACert{SHA256: hex.EncodeToString(sum[:]), Source: "boot"}, true
}

func (s *Server) Handle(method string, h Handler) {
	s.mu.Lock()
	s.handlers[method] = h
	s.mu.Unlock()
}

func (s *Server) Handler(method string) Handler {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.handlers[method]
}

func (s *Server) Calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls)
}

func (s *Server) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneState(s.st)
}

func (s *Server) SetState(st State) {
	s.mu.Lock()
	s.st = cloneState(st)
	s.mu.Unlock()
}

func cloneState(st State) State {
	b, _ := json.Marshal(st)
	var out State
	_ = json.Unmarshal(b, &out)
	return out
}

func (s *Server) Update(f func(*State)) {
	s.mu.Lock()
	f(&s.st)
	s.mu.Unlock()
}

func (s *Server) Emit(name string, data any) {
	s.mu.Lock()
	conns := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		_ = c.send(map[string]any{"event": name, "data": data})
	}
}

func (s *Server) HandleSocket(name string, h func(net.Conn)) {
	s.mu.Lock()
	if s.sockets == nil {
		s.sockets = map[string]func(net.Conn){}
	}
	s.sockets[name] = h
	s.mu.Unlock()
}

func (s *Server) SidePipe(name string) (net.Conn, bool) {
	s.mu.Lock()
	h := s.sockets[name]
	s.mu.Unlock()
	if h == nil {
		return nil, false
	}
	a, b := net.Pipe()
	go func() {
		defer b.Close()
		h(b)
	}()
	return &PeerPipe{Conn: a, UID: s.socketUID()}, true
}

func (s *Server) socketUID() *uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.SocketUID == nil {
		return nil
	}
	u := *s.st.SocketUID
	return &u
}

func (s *Server) Pipe() net.Conn {
	a, b := net.Pipe()
	go s.Serve(b)
	return &PeerPipe{Conn: a, UID: s.socketUID()}
}

func (s *Server) UploadPipe() net.Conn {
	a, b := net.Pipe()
	go s.ServeUpload(b)
	return &PeerPipe{Conn: a, UID: s.socketUID()}
}

func (s *Server) Serve(rwc io.ReadWriteCloser) {
	c := &conn{rwc: rwc}
	defer rwc.Close()
	// No event may come before the hello.
	c.wmu.Lock()
	s.mu.Lock()
	features := slices.Clone(s.st.Features)
	uid := s.st.UID
	ready := s.st.Ready
	s.conns[c] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
	}()
	hello := map[string]any{"protocol": deviceapi.Protocol, "version": deviceapi.Version, "features": features}
	if uid != nil {
		hello["uid"] = *uid
	}
	if ready != nil {
		hello["ready"] = *ready
	}
	err := c.put(map[string]any{"event": "hello", "data": hello})
	c.wmu.Unlock()
	if err != nil {
		return
	}
	br := bufio.NewReader(rwc)
	for {
		line, err := br.ReadBytes('\n')
		if err != nil {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			As     string          `json:"as"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(line, &req) != nil {
			_ = c.send(map[string]any{"id": nil, "ok": false, "error": map[string]string{"code": "bad_request", "message": "not json"}})
			continue
		}
		if len(req.Params) == 0 {
			req.Params = json.RawMessage("{}")
		}
		call := &Call{Method: req.Method, As: req.As, Params: req.Params}
		s.mu.Lock()
		if len(s.calls) < 10000 {
			s.calls = append(s.calls, req.Method)
		}
		h := s.handlers[req.Method]
		s.mu.Unlock()
		var res any
		if h == nil {
			err = &deviceapi.Error{Code: "unknown_method"}
		} else {
			res, err = h(call)
		}
		if err != nil {
			code := deviceapi.Code(err)
			if code == "" {
				code = "internal"
			}
			e := map[string]any{"code": code, "message": code}
			if de, ok := errors.AsType[*deviceapi.Error](err); ok && de.Obscured != nil {
				e["obscured"] = map[string]any{"uid": de.Obscured.UID, "package": de.Obscured.Package, "window": de.Obscured.Window}
			}
			_ = c.send(map[string]any{"id": req.ID, "ok": false, "error": e})
		} else {
			if res == nil {
				res = struct{}{}
			}
			_ = c.send(map[string]any{"id": req.ID, "ok": true, "result": res})
		}
		for _, f := range call.after {
			f()
		}
	}
}

func (s *Server) ServeUpload(rwc io.ReadWriteCloser) {
	defer rwc.Close()
	br := bufio.NewReader(rwc)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return
	}
	var h deviceapi.UploadHeader
	if json.Unmarshal(line, &h) != nil || h.Validate() != nil {
		_, _ = rwc.Write([]byte(`{"ok":false,"error":{"code":"bad_params","message":"header"}}` + "\n"))
		return
	}
	if _, err := rwc.Write([]byte(`{"ok":true}` + "\n")); err != nil {
		return
	}
	sum := sha256.New()
	n, err := io.CopyN(sum, br, h.Size)
	if err != nil || n != h.Size {
		return
	}
	digest := hex.EncodeToString(sum.Sum(nil))
	s.mu.Lock()
	s.uploads[h.ID] = deviceapi.UploadEntry{ID: h.ID, Name: h.Name, Size: h.Size, Complete: true}
	s.sums[h.ID] = digest
	s.mu.Unlock()
	_, _ = fmt.Fprintf(rwc, `{"ok":true,"id":%q,"size":%d,"sha256":%q}`+"\n", h.ID, h.Size, digest)
}

func bad() error      { return &deviceapi.Error{Code: "bad_params"} }
func notFound() error { return &deviceapi.Error{Code: "not_found"} }

func decode(c *Call, v any) error {
	if json.Unmarshal(c.Params, v) != nil {
		return bad()
	}
	return nil
}

// typing refuses text as the phone does: on a display without a text field, and for an agent also without a display when
// no field has the focus. The owner's text without a display always goes through.
func (s *Server) typing(c *Call) error {
	var p struct {
		Display *int `json:"display"`
	}
	if err := decode(c, &p); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if at := s.st.TextField; at != nil && (p.Display != nil && *p.Display != *at || c.As == "agent" && *at < 0) {
		return &deviceapi.Error{Code: "no_editor"}
	}
	return nil
}

func (s *Server) builtin() {
	ok := func(*Call) (any, error) { return nil, nil }
	s.handlers["ime.commit"] = func(c *Call) (any, error) {
		var p struct {
			Text string `json:"text"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		if err := s.typing(c); err != nil {
			return nil, err
		}
		s.Update(func(st *State) { st.Editor += p.Text })
		return nil, nil
	}
	s.handlers["ime.text"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		n := len([]rune(s.st.Editor))
		return map[string]any{"text": s.st.Editor, "selectionStart": n, "selectionEnd": n}, nil
	}
	s.handlers["ime.delete"] = func(c *Call) (any, error) {
		var p struct {
			Before int `json:"before"`
		}
		if err := decode(c, &p); err != nil || p.Before < 0 {
			return nil, bad()
		}
		if err := s.typing(c); err != nil {
			return nil, err
		}
		s.Update(func(st *State) {
			r := []rune(st.Editor)
			st.Editor = string(r[:max(0, len(r)-p.Before)])
		})
		return nil, nil
	}
	s.handlers["ime.action"] = func(c *Call) (any, error) {
		if err := s.typing(c); err != nil {
			return nil, err
		}
		s.Update(func(st *State) { st.EditorActions++ })
		return nil, nil
	}
	for _, m := range []string{"device.batteryReset", "location.clear", "camera.clear"} {
		s.handlers[m] = ok
	}
	for _, m := range []string{"input.tap", "input.swipe", "input.touch", "input.key"} {
		s.handlers[m] = func(c *Call) (any, error) {
			var p struct {
				Display int `json:"display"`
			}
			if err := decode(c, &p); err != nil {
				return nil, err
			}
			if s.mu.Lock(); !slices.ContainsFunc(s.st.Displays, func(d deviceapi.Display) bool { return d.ID == p.Display }) {
				s.mu.Unlock()
				return nil, notFound()
			}
			s.mu.Unlock()
			return nil, nil
		}
	}
	s.handlers["ping"] = func(*Call) (any, error) { return map[string]int{"version": deviceapi.Version}, nil }
	s.handlers["display.list"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return map[string]any{"displays": slices.Clone(s.st.Displays)}, nil
	}
	s.handlers["display.create"] = func(c *Call) (any, error) {
		var p deviceapi.DisplaySpec
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if len(s.st.Displays) > 8 {
			return nil, &deviceapi.Error{Code: "busy"}
		}
		d := deviceapi.Display{ID: s.next, Name: cmp.Or(p.Name, fmt.Sprintf("popcan-%d", s.next)), Width: or(p.Width, 1080), Height: or(p.Height, 2400), DPI: or(p.DPI, 420), State: 2, Popcan: true}
		s.next++
		s.st.Displays = append(s.st.Displays, d)
		return d, nil
	}
	s.handlers["display.remove"] = func(c *Call) (any, error) {
		var p struct {
			ID int `json:"id"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		i := slices.IndexFunc(s.st.Displays, func(d deviceapi.Display) bool { return d.ID == p.ID && d.Popcan })
		if i < 0 {
			return nil, notFound()
		}
		s.st.Displays = slices.Delete(s.st.Displays, i, i+1)
		s.st.Tasks = slices.DeleteFunc(s.st.Tasks, func(t deviceapi.Task) bool { return t.Display == p.ID })
		return nil, nil
	}
	s.handlers["display.screenshot"] = func(c *Call) (any, error) {
		var p struct {
			ID      int `json:"id"`
			MaxSize int `json:"maxSize"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		i := slices.IndexFunc(s.st.Displays, func(d deviceapi.Display) bool { return d.ID == p.ID })
		var d deviceapi.Display
		if i >= 0 {
			d = s.st.Displays[i]
		}
		s.frame++
		frame := s.frame
		s.mu.Unlock()
		if i < 0 {
			return nil, notFound()
		}
		w, h := scale(d.Width, d.Height, p.MaxSize)
		return map[string]any{"id": d.ID, "width": w, "height": h, "png": Frame(w, h, frame)}, nil
	}
	s.handlers["display.launch"] = func(c *Call) (any, error) {
		var p deviceapi.LaunchRequest
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		if p.URI != "" && p.Package == "" && (strings.HasPrefix(p.URI, "https://") || strings.HasPrefix(p.URI, "http://")) {
			p.Package = "org.chromium.chrome"
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if p.URI != "" {
			s.st.Opened = append(s.st.Opened, p.URI)
		}
		i := slices.IndexFunc(s.st.Apps, func(a deviceapi.App) bool { return a.Package == p.Package })
		if i < 0 {
			return nil, notFound()
		}
		comp := p.Package + "/" + s.st.Apps[i].Activity
		s.st.Tasks = append([]deviceapi.Task{{TaskID: len(s.st.Tasks) + 1, Display: p.Display, Package: p.Package, User: p.User, Component: comp, Top: comp}}, s.st.Tasks...)
		return map[string]string{"component": p.Package + "/" + s.st.Apps[i].Activity}, nil
	}
	s.handlers["clipboard.set"] = func(c *Call) (any, error) {
		var p struct {
			Text      string `json:"text"`
			Sensitive bool   `json:"sensitive"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.st.Clipboard, s.st.ClipSensitive = p.Text, p.Sensitive
		return map[string]any{"empty": p.Text == "", "text": p.Text, "sensitive": p.Sensitive, "source": "set"}, nil
	}
	s.handlers["clipboard.clear"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.st.Clipboard, s.st.ClipSensitive = "", false
		return map[string]bool{"empty": true}, nil
	}
	s.handlers["tasks.list"] = func(c *Call) (any, error) {
		var p struct {
			Display *int `json:"display"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []deviceapi.Task{}
		for _, t := range s.st.Tasks {
			if p.Display == nil || *p.Display == t.Display {
				out = append(out, t)
			}
		}
		return map[string]any{"tasks": out}, nil
	}
	s.handlers["ui.tree"] = func(c *Call) (any, error) {
		var p struct {
			Display *int `json:"display"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []deviceapi.Window{}
		for _, w := range s.st.Windows {
			if p.Display == nil || *p.Display == w.Display {
				out = append(out, w)
			}
		}
		return map[string]any{"windows": out, "truncated": false}, nil
	}
	s.handlers["ui.watch"] = func(c *Call) (any, error) {
		var p struct {
			On *bool `json:"on"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		return map[string]any{"watching": p.On == nil || *p.On}, nil
	}
	s.handlers["ui.find"] = func(c *Call) (any, error) {
		var p struct {
			deviceapi.Selector
			Limit int `json:"limit"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		return map[string]any{"matches": s.find(p.Selector, or(p.Limit, 20))}, nil
	}
	s.handlers["ui.act"] = func(c *Call) (any, error) {
		var p deviceapi.ActRequest
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		if p.Ref != "" {
			if s.byRef(p.Ref) {
				return map[string]string{"ref": p.Ref, "via": "accessibility"}, nil
			}
			return nil, notFound()
		}
		m := s.find(p.Selector, 1)
		if len(m) == 0 {
			return nil, &deviceapi.Error{Code: "timeout"}
		}
		return map[string]string{"ref": m[0].Ref, "via": "accessibility"}, nil
	}
	s.handlers["apps.list"] = func(c *Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		out := slices.Clone(s.st.Apps)
		for i := range out {
			out[i].Running = s.st.Running[out[i].Package]
		}
		return map[string]any{"apps": out}, nil
	}
	s.handlers["apps.icon"] = func(c *Call) (any, error) {
		var p struct {
			Package string `json:"package"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		i := slices.IndexFunc(s.st.Apps, func(a deviceapi.App) bool { return a.Package == p.Package })
		s.mu.Unlock()
		if i < 0 {
			return nil, notFound()
		}
		return map[string]any{"package": p.Package, "png": Frame(48, 48, len(p.Package))}, nil
	}
	s.handlers["apps.colors"] = func(c *Call) (any, error) {
		var p struct {
			Package string `json:"package"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if !slices.ContainsFunc(s.st.Apps, func(a deviceapi.App) bool { return a.Package == p.Package }) {
			return nil, notFound()
		}
		col := s.st.AppColors[p.Package]
		return map[string]any{"package": p.Package, "primary": col.Primary, "accent": col.Accent, "background": col.Background}, nil
	}
	s.appControl()
	s.passkeys()
	s.appSettings()
	s.handlers["packages.list"] = func(c *Call) (any, error) {
		var p struct {
			AllUsers bool `json:"allUsers"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []deviceapi.Package{}
		for _, x := range s.st.Packages {
			switch {
			case p.AllUsers:
				x.Users = storeUsers(x)
			case x.In(0):
				x.Users = nil
			default:
				continue
			}
			out = append(out, x)
		}
		slices.SortFunc(out, func(a, b deviceapi.Package) int { return strings.Compare(a.Package, b.Package) })
		return map[string]any{"packages": out}, nil
	}
	s.handlers["packages.uploads"] = func(c *Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []deviceapi.UploadEntry{}
		for _, u := range s.uploads {
			out = append(out, u)
		}
		slices.SortFunc(out, func(a, b deviceapi.UploadEntry) int { return strings.Compare(a.ID, b.ID) })
		return map[string]any{"uploads": out}, nil
	}
	s.handlers["packages.discard"] = func(c *Call) (any, error) {
		var p struct {
			Upload string `json:"upload"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := s.uploads[p.Upload]; !ok {
			return nil, notFound()
		}
		delete(s.uploads, p.Upload)
		return map[string]string{"upload": p.Upload}, nil
	}
	s.handlers["packages.info"] = func(c *Call) (any, error) {
		var p struct {
			Upload string `json:"upload"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := s.uploads[p.Upload]; !ok {
			return nil, notFound()
		}
		apk := s.uploadedPackage(p.Upload)
		info := deviceapi.PackageInfo{Package: apk.Package, Label: s.uploads[p.Upload].Name, Format: "apk", VersionCode: apk.VersionCode, VersionName: apk.VersionName, MinSDK: 26, ABIs: []string{"arm64-v8a", "x86_64"}, Permissions: []string{"android.permission.INTERNET"}, Bytes: s.uploads[p.Upload].Size}
		if i := slices.IndexFunc(s.st.Packages, func(x deviceapi.Package) bool { return x.Package == apk.Package }); i >= 0 {
			old := s.st.Packages[i]
			info.Installed = &deviceapi.PackageInstalled{VersionCode: old.VersionCode, VersionName: old.VersionName}
		}
		if slices.Contains(s.st.Features, deviceapi.FeaturePackageSigners) {
			info.Signers = apk.Signers
		}
		return info, nil
	}
	s.handlers["packages.install"] = func(c *Call) (any, error) {
		var p deviceapi.InstallRequest
		if err := decode(c, &p); err != nil || len(p.Uploads) == 0 {
			return nil, bad()
		}
		id := p.Uploads[0]
		s.mu.Lock()
		u, ok := s.uploads[id]
		apk := s.uploadedPackage(id)
		if ok {
			delete(s.uploads, id)
			delete(s.sums, id)
		}
		s.mu.Unlock()
		if !ok {
			return nil, notFound()
		}
		pkg := apk.Package
		c.After(func() {
			s.mu.Lock()
			s.st.Packages = slices.DeleteFunc(s.st.Packages, func(x deviceapi.Package) bool { return x.Package == pkg })
			s.st.Packages = append(s.st.Packages, apk)
			s.st.Apps = append(slices.DeleteFunc(s.st.Apps, func(x deviceapi.App) bool { return x.Package == pkg }), deviceapi.App{Package: pkg, Activity: pkg + ".Main", Label: u.Name})
			s.mu.Unlock()
			s.netInstallPackage(pkg)
			s.Emit("packages.installed", map[string]any{"id": id, "package": pkg, "format": "apk", "versionCode": apk.VersionCode, "versionName": apk.VersionName, "splits": []string{}, "ms": 10})
		})
		return map[string]any{"id": id, "queued": 0}, nil
	}
	s.handlers["packages.uninstall"] = func(c *Call) (any, error) {
		var p struct {
			Package  string `json:"package"`
			KeepData bool   `json:"keepData"`
			User     int    `json:"user"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if at := slices.IndexFunc(s.st.Packages, func(x deviceapi.Package) bool { return x.Package == p.Package }); at < 0 || !s.st.Packages[at].In(p.User) {
			return nil, notFound()
		} else if left := slices.DeleteFunc(storeUsers(s.st.Packages[at]), func(u int) bool { return u == p.User }); p.User > 0 && len(left) > 0 {
			s.st.Packages[at].Users = left
			return map[string]any{"package": p.Package, "keptData": p.KeepData, "user": p.User}, nil
		}
		n := len(s.st.Packages)
		s.st.Packages = slices.DeleteFunc(s.st.Packages, func(x deviceapi.Package) bool { return x.Package == p.Package })
		if len(s.st.Packages) == n {
			return nil, notFound()
		}
		s.st.Apps = slices.DeleteFunc(s.st.Apps, func(x deviceapi.App) bool { return x.Package == p.Package })
		c.After(func() { s.netUninstall(p.Package) })
		return map[string]any{"package": p.Package, "keptData": p.KeepData}, nil
	}
	s.handlers["notifications.list"] = func(c *Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return map[string]any{"notifications": slices.Clone(s.st.Notifications)}, nil
	}
	type noted struct {
		Key   string `json:"key"`
		User  int    `json:"user"`
		All   bool   `json:"all"`
		Index int    `json:"index"`
	}
	same := func(p noted) func(deviceapi.Notification) bool {
		told := slices.Contains(s.st.Features, deviceapi.FeatureNotificationUsers)
		return func(x deviceapi.Notification) bool { return x.Key == p.Key && (!told || x.User == p.User) }
	}
	removeNotification := func(c *Call, p noted, reason int) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		i := slices.IndexFunc(s.st.Notifications, same(p))
		if i < 0 {
			return nil, notFound()
		}
		user := s.st.Notifications[i].User
		s.st.Notifications = slices.Delete(slices.Clone(s.st.Notifications), i, i+1)
		c.After(func() {
			data := map[string]any{"key": p.Key, "reason": reason}
			if user > 0 {
				data["user"] = user
			}
			s.Emit("notification.removed", data)
		})
		return nil, nil
	}
	s.handlers["notifications.open"] = func(c *Call) (any, error) {
		var p noted
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		return removeNotification(c, p, 1)
	}
	s.handlers["notifications.action"] = func(c *Call) (any, error) {
		var p noted
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		i := slices.IndexFunc(s.st.Notifications, same(p))
		switch {
		case i < 0:
			return nil, notFound()
		case p.Index < 0 || p.Index >= len(s.st.Notifications[i].Actions):
			return nil, bad()
		}
		return nil, nil
	}
	s.handlers["notifications.dismiss"] = func(c *Call) (any, error) {
		var p noted
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		if p.All {
			s.mu.Lock()
			defer s.mu.Unlock()
			told := slices.Contains(s.st.Features, deviceapi.FeatureNotificationUsers)
			s.st.Notifications = slices.DeleteFunc(slices.Clone(s.st.Notifications), func(x deviceapi.Notification) bool { return x.Clearable && (!told || x.User == p.User) })
			return nil, nil
		}
		return removeNotification(c, p, 2)
	}
	s.handlers["contacts.visibility.set"] = func(c *Call) (any, error) {
		var v deviceapi.ContactsVisibility
		if err := decode(c, &v); err != nil {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.st.Visibility == nil {
			s.st.Visibility = map[string]deviceapi.ContactsVisibility{}
		}
		if v.Mode == "all" {
			delete(s.st.Visibility, v.Package)
		} else {
			s.st.Visibility[v.Package] = v
		}
		return v, nil
	}
	s.handlers["contacts.visibility.list"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		apps := []deviceapi.ContactsVisibility{}
		for _, k := range slices.Sorted(maps.Keys(s.st.Visibility)) {
			apps = append(apps, s.st.Visibility[k])
		}
		return map[string]any{"apps": apps, "ready": true}, nil
	}
	s.handlers["ca.list"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return map[string]any{"certificates": s.st.CAs}, nil
	}
	s.handlers["ca.add"] = func(c *Call) (any, error) {
		var p struct {
			PEM string `json:"pem"`
		}
		if err := decode(c, &p); err != nil || !strings.Contains(p.PEM, "BEGIN CERTIFICATE") {
			return nil, bad()
		}
		blk, _ := pem.Decode([]byte(p.PEM))
		if blk == nil {
			return nil, bad()
		}
		sum := sha256.Sum256(blk.Bytes)
		cert := deviceapi.CACert{SHA256: hex.EncodeToString(sum[:]), Source: "runtime"}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.st.CAs = append(s.st.CAs, cert)
		return cert, nil
	}
	s.handlers["net.isolation.set"] = func(c *Call) (any, error) {
		var p struct {
			Ports   []int     `json:"ports"`
			Subnets *[]string `json:"subnets"`
		}
		if err := decode(c, &p); err != nil || len(p.Ports) > 64 {
			return nil, bad()
		}
		var extra []string
		if p.Subnets != nil {
			s.mu.Lock()
			ok := slices.Contains(s.st.Features, "isolationSubnets")
			s.mu.Unlock()
			if len(*p.Subnets) > 32 || !ok {
				return nil, bad()
			}
			for _, v := range *p.Subnets {
				pf, err := netip.ParsePrefix(v)
				if err != nil || pf.Addr().IsLoopback() || (pf.Addr().Is4() && pf.Bits() < 8) || (pf.Addr().Is6() && pf.Bits() < 16) {
					return nil, bad()
				}
			}
			extra = slices.Clone(*p.Subnets)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.st.Isolated = slices.Clone(p.Ports)
		s.st.ExtraSubnets = extra
		return deviceapi.Isolation{Applied: true, Ports: append([]int{5555}, p.Ports...), ExtraPorts: p.Ports, ExtraSubnets: append([]string{}, extra...)}, nil
	}
	s.handlers["device.state"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.st.Device, nil
	}
	s.handlers["device.rotation"] = func(c *Call) (any, error) {
		var p struct {
			Rotation deviceapi.Rotation `json:"rotation"`
		}
		if err := decode(c, &p); err != nil || p.Rotation == "" {
			return nil, bad()
		}
		s.Update(func(st *State) { st.Device.Rotation = p.Rotation })
		return nil, nil
	}
	s.handlers["device.battery"] = func(c *Call) (any, error) {
		var p deviceapi.Battery
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.Update(func(st *State) {
			if st.Device.Battery == nil {
				st.Device.Battery = &deviceapi.BatteryState{}
			}
			if p.Level != nil {
				st.Device.Battery.Level = p.Level
			}
			if p.Plugged != "" {
				st.Device.Battery.Plugged = p.Plugged
			}
		})
		return nil, nil
	}
	s.handlers["device.locale"] = func(c *Call) (any, error) {
		var p struct {
			Locales string `json:"locales"`
		}
		if err := decode(c, &p); err != nil || p.Locales == "" {
			return nil, bad()
		}
		s.Update(func(st *State) { st.Device.Locales = p.Locales })
		return nil, nil
	}
	s.handlers["device.time"] = func(c *Call) (any, error) {
		var p struct {
			Timezone string `json:"timezone"`
			Hour24   *bool  `json:"hour24"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.Update(func(st *State) {
			if p.Timezone != "" {
				st.Device.Timezone = p.Timezone
			}
			if p.Hour24 != nil {
				st.Device.Hour24 = *p.Hour24
			}
		})
		return nil, nil
	}
	s.handlers["device.theme"] = func(c *Call) (any, error) {
		var p deviceapi.Theme
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.Update(func(st *State) {
			if p.Dark != nil {
				st.Device.Dark = *p.Dark
			}
			if p.Accent != nil {
				st.Device.Accent = *p.Accent
			}
			if p.Style != "" {
				st.Device.Style = p.Style
			}
		})
		return nil, nil
	}
	s.handlers["device.network"] = func(c *Call) (any, error) {
		var p struct {
			Airplane *bool `json:"airplane"`
			Wifi     *bool `json:"wifi"`
		}
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.Update(func(st *State) {
			if p.Airplane != nil {
				st.Device.Airplane = *p.Airplane
			}
			if p.Wifi != nil {
				st.Device.Wifi = *p.Wifi
			}
		})
		return nil, nil
	}
	s.handlers["location.set"] = func(c *Call) (any, error) {
		var p deviceapi.Location
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		s.Update(func(st *State) { st.Device.Location = &p })
		return nil, nil
	}
	s.handlers["sensors.list"] = func(*Call) (any, error) {
		return map[string]any{"sensors": []deviceapi.Sensor{{Sensor: "accelerometer", Values: []float64{0, 9.81, 0}}, {Sensor: "light", Values: []float64{300}}}}, nil
	}
	s.handlers["camera.status"] = func(*Call) (any, error) {
		return map[string]any{"cameras": []deviceapi.Camera{{Camera: "back", Source: "none"}, {Camera: "front", Source: "none"}}}, nil
	}
	s.handlers["camera.image"] = func(*Call) (any, error) { return map[string]int{"width": 1, "height": 1}, nil }
}

func (s *Server) find(sel deviceapi.Selector, limit int) []deviceapi.Node {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []deviceapi.Node{}
	var walk func(ns []deviceapi.Node)
	walk = func(ns []deviceapi.Node) {
		for _, n := range ns {
			if len(out) >= limit {
				return
			}
			if matches(sel, n) {
				m := n
				m.Children = nil
				out = append(out, m)
			}
			walk(n.Children)
		}
	}
	for _, w := range s.st.Windows {
		if sel.Display == nil || *sel.Display == w.Display {
			walk(w.Nodes)
		}
	}
	return out
}

func (s *Server) byRef(ref string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	var found bool
	var walk func(ns []deviceapi.Node)
	walk = func(ns []deviceapi.Node) {
		for _, n := range ns {
			if n.Ref == ref {
				found = true
			}
			walk(n.Children)
		}
	}
	for _, w := range s.st.Windows {
		walk(w.Nodes)
	}
	return found
}

func matches(sel deviceapi.Selector, n deviceapi.Node) bool {
	has := func(want, got string) bool {
		if want == "" {
			return true
		}
		if sel.Exact {
			return want == got
		}
		return strings.Contains(strings.ToLower(got), strings.ToLower(want))
	}
	return (sel.Role == "" || sel.Role == n.Role) && has(sel.Name, n.Name) && has(sel.Text, n.Text) && has(sel.Desc, n.Desc) &&
		(sel.ID == "" || n.ID == sel.ID || strings.HasSuffix(n.ID, ":id/"+sel.ID)) && (sel.Class == "" || sel.Class == n.Class) &&
		(sel.Package == "" || sel.Package == n.Package) && (sel.Clickable == nil || *sel.Clickable == n.Clickable)
}

func or(v, d int) int {
	if v <= 0 {
		return d
	}
	return v
}

func scale(w, h, maxSize int) (int, int) {
	if maxSize <= 0 {
		maxSize = 480
	}
	m := max(w, h)
	if m <= maxSize {
		return w, h
	}
	return max(1, w*maxSize/m), max(1, h*maxSize/m)
}

type frame struct{ w, h, seed int }

var frames sync.Map

// Frame is a picture of one colour, made once. It is written without image/png, which with the race detector takes a second
// for a whole screen: every row below the first says that it equals the one above.
func Frame(w, h, seed int) []byte {
	key := frame{w, h, seed}
	if b, ok := frames.Load(key); ok {
		return slices.Clone(b.([]byte))
	}
	var data bytes.Buffer
	z, _ := zlib.NewWriterLevel(&data, zlib.BestSpeed)
	row := make([]byte, 1+3*w)
	copy(row[1:], bytes.Repeat([]byte{uint8(seed * 40), uint8(120 + seed*7), 200}, w))
	_, _ = z.Write(row)
	clear(row)
	row[0] = 2
	for range h - 1 {
		_, _ = z.Write(row)
	}
	_ = z.Close()
	head := binary.BigEndian.AppendUint32(nil, uint32(w))
	head = append(binary.BigEndian.AppendUint32(head, uint32(h)), 8, 2, 0, 0, 0)
	out := []byte("\x89PNG\r\n\x1a\n")
	for _, c := range []struct {
		name string
		data []byte
	}{{"IHDR", head}, {"IDAT", data.Bytes()}, {"IEND", nil}} {
		out = binary.BigEndian.AppendUint32(out, uint32(len(c.data)))
		at := len(out)
		out = append(append(out, c.name...), c.data...)
		out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[at:]))
	}
	frames.Store(key, out)
	return slices.Clone(out)
}

func (s *Server) uploadedPackage(id string) deviceapi.Package {
	if p, ok := s.st.APKs[s.sums[id]]; ok {
		p.Enabled = true
		return p
	}
	pkg := "com.example." + strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' {
			return r
		}
		return -1
	}, strings.ToLower(id))
	return deviceapi.Package{Package: pkg, VersionName: "1.0", VersionCode: 1, Enabled: true}
}
