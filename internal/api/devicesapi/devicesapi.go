package devicesapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/sidecar"
	"github.com/popcan-app/popcan/internal/signin"
)

const (
	scopeRead  = "devices.read"
	scopeWrite = "devices.write"
	tag        = "Devices"
	callWait   = 30 * time.Second
)

type Forwarding interface {
	DeviceForwarding(ctx context.Context) bool
	SetDeviceForwarding(ctx context.Context, on bool) error
}

type Permissions interface {
	Choose(ctx context.Context, pkg, group, level string, call func() error) error
	ChooseAccess(ctx context.Context, pkg string, set deviceapi.AppAccessSet, call func() error) error
	Kick()
}

type Handler struct {
	m           *fleet.Manager
	fwd         Forwarding
	health      time.Duration
	log         *slog.Logger
	streams     *limiter
	policy      Policy
	forwarding  AppForwarding
	browsers    Browsers
	perms       Permissions
	uninstalled func(ctx context.Context, pkg string)
	copied      func(ctx context.Context, pkg string, user int)
	touch       func(ctx context.Context, display int, text bool) error
	used        func(display int)
	launched    func(ctx context.Context, app string)
	switched    func(ctx context.Context)
	secrets     *signin.Mask
	rates       func(ctx context.Context) FrameRates
	holder      func(display int) (string, bool)
	present     func(display int)
	excluded    func(ctx context.Context) []string
	notice      func(ctx context.Context, n deviceapi.Notification) (deviceapi.Notification, bool)
	a11yOn      func(ctx context.Context) bool
	readingOff  func(ctx context.Context) bool
	repair      A11yRepair
	reader      func(ctx context.Context, display int) (ReaderPage, error)
	code        func(ctx context.Context) (code, from string, ok bool)
	a11yMu      sync.Mutex
	a11ySubs    map[int]int
	voice       Voice
	logRead     func(ctx context.Context)
	as          func(ctx context.Context, c *deviceapi.Client) (*deviceapi.Client, error)
	said        saying
	captioning  atomic.Bool
	lately      lately
	// soon is soonWait but in tests.
	soon time.Duration
}

type Options struct {
	Forwarding    Forwarding
	UpdateHealth  time.Duration
	MaxStreams    int
	Log           *slog.Logger
	Policy        Policy
	AppForwarding AppForwarding
	Browsers      Browsers
	Permissions   Permissions
	// Touch may refuse an input of an open stream; text goes to whatever has the focus.
	Touch func(ctx context.Context, display int, text bool) error
	// Used is told of a display somebody works on over REST, before the phone is.
	Used func(display int)
	// Launched is told of an app somebody opens over REST, as package or package@user, before the phone is.
	Launched func(ctx context.Context, app string)
	// Copied hears of an app put into an Android profile, and with an empty package of a removed profile.
	Copied func(ctx context.Context, pkg string, user int)
	// Switched hears that an app was turned on or off, which the phone sends no event about.
	Switched func(ctx context.Context)
	// Secrets are hidden on screens that go to anyone but the owner's own session.
	Secrets *signin.Mask
	// Uninstalled hears of every package uninstalled through the API, so app presence is refreshed at once.
	Uninstalled func(ctx context.Context, pkg string)
	// FrameRates caps the frames a second of live screens, read when a stream opens.
	FrameRates func(ctx context.Context) FrameRates
	// Holder names the agent that holds a display; the accessibility socket only reads while one does.
	Holder func(display int) (string, bool)
	// Present hears that the owner is at the accessibility socket of a display in a focused tab.
	Present func(display int)
	// Excluded lists the apps the accessibility socket shows nothing of (a11y.excludePackages).
	Excluded func(ctx context.Context) []string
	// Notice is a notification as anybody but the owner may see it, or false. Without it they see none.
	Notice func(ctx context.Context, n deviceapi.Notification) (deviceapi.Notification, bool)
	// ReadingOff says whether the owner turned reading the screen off; the socket then says so and shows nothing.
	ReadingOff func(ctx context.Context) bool
	// A11yOn says whether the owner turned Accessibility mode on; the socket opens only then.
	A11yOn func(ctx context.Context) bool
	// Repair applies the owner's fixes and guessed labels to the mirror, and recognises screens with no tree.
	Repair A11yRepair
	// Reader reads the web page a display shows, for the Reader of the text view.
	Reader func(ctx context.Context, display int) (ReaderPage, error)
	// Code is the newest one-time code the owner got and where it came from, for "fill code".
	Code func(ctx context.Context) (code, from string, ok bool)
	// As is the phone as whoever asks may use it: marked as an agent's for anyone but the owner.
	As func(ctx context.Context, c *deviceapi.Client) (*deviceapi.Client, error)
	// Voice writes down what the phone plays as captions and says typed text into its microphone.
	Voice Voice
	// LogRead hears that the phone's log was read.
	LogRead func(ctx context.Context)
}

func Register(s *api.Server, m *fleet.Manager, o Options) *Handler {
	if o.MaxStreams <= 0 {
		o.MaxStreams = 4
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	s.PrefixSchemas(reflect.TypeFor[deviceapi.Display]().PkgPath(), "Device")
	s.PrefixSchemas(reflect.TypeFor[Handler]().PkgPath(), "Device")
	h := &Handler{m: m, fwd: o.Forwarding, health: o.UpdateHealth, log: o.Log, streams: newLimiter(o.MaxStreams), policy: o.Policy, forwarding: o.AppForwarding, browsers: o.Browsers, perms: o.Permissions, uninstalled: o.Uninstalled, secrets: o.Secrets, copied: o.Copied, switched: o.Switched, touch: o.Touch, used: o.Used, launched: o.Launched, holder: o.Holder, present: o.Present, excluded: o.Excluded, notice: o.Notice, a11yOn: o.A11yOn, readingOff: o.ReadingOff, repair: o.Repair, reader: o.Reader, code: o.Code, voice: o.Voice, logRead: o.LogRead, as: o.As, a11ySubs: map[int]int{}, rates: o.FrameRates, soon: soonWait}
	h.registerDevices(s)
	h.registerControl(s)
	h.registerApps(s)
	h.registerProfiles(s)
	h.registerAppSettings(s)
	h.registerInspector(s)
	h.registerContacts(s)
	h.registerPolicy(s)
	h.registerLogs(s)
	h.registerBrowser(s)
	h.registerDictation(s)
	h.registerReader(s)
	h.registerHearing(s)
	s.Mux.Handle("GET /api/v1/device/displays/{display}/stream", s.Raw(scopeWrite, h.stream))
	s.Mux.Handle("GET /api/v1/device/displays/{display}/video", s.Raw(scopeWrite, h.video))
	s.Mux.Handle("GET /api/v1/device/displays/{display}/a11y", s.Raw(scopeA11y, h.a11y))
	s.Mux.Handle("GET /api/v1/device/camera/feed", s.Raw(scopeWrite, h.cameraFeed))
	s.Mux.Handle("GET /api/v1/device/audio", s.Raw(scopeWrite, h.audio))
	s.Mux.Handle("GET /api/v1/device/microphone", s.Raw(scopeWrite, h.microphone))
	return h
}

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}}, scope)
}

type Empty struct{}

func Err(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[huma.StatusError](err); ok {
		return err
	}
	if code := deviceapi.Code(err); code != "" {
		msg := "device error " + code
		switch code {
		case "not_found":
			return huma.Error404NotFound(msg)
		case "bad_params", "bad_request", "unknown_method", "invalid":
			return huma.Error400BadRequest(msg)
		case "no_editor":
			return huma.Error409Conflict("no text field has the focus there; an app that reads keys itself takes them from the key operation")
		case "too_many_windows":
			return huma.Error409Conflict("the browser takes no more windows and none of the open ones may be closed; close one, or open the address on a display that has a window")
		case "excluded":
			return huma.Error403Forbidden("this app is not to be read (Settings, Accessibility)")
		case "reading_off":
			return huma.Error403Forbidden("reading the screen is off (Settings, Accessibility)")
		case "unsupported":
			return huma.Error501NotImplemented(msg)
		case "busy", "conflict", "downgrade", "signature", "incompatible", "rejected", "nothing_pending":
			return huma.Error409Conflict(msg)
		case "not_ready", "helper_unavailable", "hal_unavailable":
			return huma.Error503ServiceUnavailable(msg)
		case "timeout":
			return huma.Error504GatewayTimeout(msg)
		}
		return huma.Error502BadGateway(msg)
	}
	switch {
	case errors.Is(err, agenttools.ErrReadingOff):
		return huma.Error403Forbidden("reading the screen is off (Settings, Accessibility)")
	case errors.Is(err, agenttools.ErrDenied):
		return huma.Error403Forbidden("the owner keeps apps from agents")
	case errors.Is(err, fleet.ErrAway), errors.Is(err, wire.ErrAway):
		return huma.Error503ServiceUnavailable("the phone's machine is away; the phone goes on, and what waits for it does too once the machine is back")
	case errors.Is(err, wire.ErrProtocol):
		return huma.Error503ServiceUnavailable("the phone's machine needs an update of Popcan")
	case errors.Is(err, wire.ErrUnknown):
		return huma.Error503ServiceUnavailable("the phone's machine was cut off, and it is not known yet how this ended; Popcan looks again by itself")
	case errors.Is(err, wire.ErrTerm):
		return huma.Error409Conflict("another Popcan gives orders to the phone's machine")
	case errors.Is(err, wire.ErrPlacement):
		return huma.Error409Conflict("the phone is not on this machine any more")
	case errors.Is(err, devices.ErrNotFound):
		return huma.Error404NotFound("device not found")
	case errors.Is(err, devices.ErrInvalid), errors.Is(err, deviceapi.ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid request")
	case errors.Is(err, devices.ErrExists):
		return huma.Error409Conflict("already exists")
	case errors.Is(err, fleet.ErrComing):
		return huma.Error409Conflict("the phone from your other server is not here yet, and this one would begin empty; wait for it, or begin with an empty phone on the page with the copies of the phone")
	case errors.Is(err, fleet.ErrHalf):
		return huma.Error409Conflict("the phone's data is not whole; restore a backup of the phone first")
	case errors.Is(err, devices.ErrUnfinished):
		return huma.Error409Conflict("the phone's data here is a copy that was not finished; use the phone on the server it was copied from, or restore a backup of the phone")
	case errors.Is(err, fleet.ErrKept):
		return huma.Error409Conflict("a move left an older phone; go back to it or delete it on the page about the server of the phone")
	case errors.Is(err, devices.ErrState):
		return huma.Error409Conflict("not possible in the device's current state")
	case errors.Is(err, devices.ErrLimit):
		return huma.Error409Conflict("limit reached")
	case errors.Is(err, fleet.ErrOff):
		return huma.Error409Conflict("the owner turned the phone off")
	case errors.Is(err, fleet.ErrNoSpace):
		return huma.NewError(http.StatusInsufficientStorage, "the disk has no space for a copy of the phone")
	case errors.Is(err, fleet.ErrNotRunning):
		return huma.Error409Conflict("device is not running")
	case errors.Is(err, fleet.ErrUnsupported):
		return huma.Error501NotImplemented("the devices provider cannot do this")
	case errors.Is(err, fleet.ErrUpdateFailed):
		return huma.Error502BadGateway("the new image did not start; the device was rolled back")
	case errors.Is(err, fleet.ErrBusy), errors.Is(err, sidecar.ErrBusy):
		return huma.Error503ServiceUnavailable("device is busy")
	case errors.Is(err, devices.ErrHost):
		return huma.Error503ServiceUnavailable("the host has no binder devices for the phone; run popcan doctor, which says what to do")
	case errors.Is(err, devices.ErrDiskFull):
		return huma.NewError(http.StatusInsufficientStorage, "the disk has no space for the image")
	case errors.Is(err, devices.ErrUnsigned):
		return api.Coded(http.StatusConflict, "signature", "the signature of the image does not fit, so it was not fetched")
	case errors.Is(err, devices.ErrDownload):
		return huma.Error503ServiceUnavailable("the image did not arrive")
	case errors.Is(err, devices.ErrUnavailable), errors.Is(err, sidecar.ErrUnavailable):
		return huma.Error503ServiceUnavailable("device is unavailable")
	case errors.Is(err, context.DeadlineExceeded):
		return huma.Error504GatewayTimeout("device did not answer in time")
	case errors.Is(err, deviceapi.ErrClosed), errors.Is(err, deviceapi.ErrProtocol), errors.Is(err, deviceapi.ErrTooLarge),
		errors.Is(err, deviceapi.ErrVersion), errors.Is(err, sidecar.ErrUnauthorized), errors.Is(err, sidecar.ErrBadEndpoint):
		return huma.Error502BadGateway("device connection failed")
	}
	return api.Fail(err, "internal error")
}

func (h *Handler) do(ctx context.Context, f func(context.Context, *deviceapi.Client) error) error {
	return h.through(ctx, callWait, h.m.Do, f)
}

// apart is do for a call that takes long: it has a connection of its own and goes on when the caller leaves.
func (h *Handler) apart(ctx context.Context, wait time.Duration, f func(context.Context, *deviceapi.Client) error) error {
	return h.through(context.WithoutCancel(ctx), wait, h.m.Apart, f)
}

func (h *Handler) through(ctx context.Context, wait time.Duration, on func(context.Context, func(*deviceapi.Client) error) error, f func(context.Context, *deviceapi.Client) error) error {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	return Err(h.over(ctx, on, f))
}

func (h *Handler) over(ctx context.Context, on func(context.Context, func(*deviceapi.Client) error) error, f func(context.Context, *deviceapi.Client) error) error {
	h.m.Touch()
	return on(ctx, func(c *deviceapi.Client) error {
		c, err := h.asked(ctx, c)
		if err != nil {
			return err
		}
		return f(ctx, c)
	})
}

func (h *Handler) asked(ctx context.Context, c *deviceapi.Client) (*deviceapi.Client, error) {
	if h.as == nil {
		return c, nil
	}
	return h.as(ctx, c)
}

// hidden is the mask for who asks: none for the owner, who sees the phone as it is.
func (h *Handler) hidden(ctx context.Context) *signin.Mask {
	if p, _ := api.PrincipalFrom(ctx); p.Kind == "owner" {
		return nil
	}
	return h.secrets
}

type limiter struct{ ch chan struct{} }

func newLimiter(n int) *limiter { return &limiter{ch: make(chan struct{}, n)} }

func (l *limiter) try() bool {
	select {
	case l.ch <- struct{}{}:
		return true
	default:
		return false
	}
}

func (l *limiter) done() { <-l.ch }

func registerList[O any](s *api.Server, h *Handler, id, path, summary string, f func(context.Context, *deviceapi.Client) ([]O, error)) {
	api.Register(s, op(id, http.MethodGet, path, summary, scopeRead), func(ctx context.Context, _ *Empty) (*struct{ Body []O }, error) {
		var out []O
		err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
			var err error
			out, err = f(ctx, c)
			return err
		})
		if err != nil {
			return nil, err
		}
		if out == nil {
			out = []O{}
		}
		return &struct{ Body []O }{Body: out}, nil
	})
}
