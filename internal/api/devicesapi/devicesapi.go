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

type BeforeUpdate func(ctx context.Context, what string) error

type Handler struct {
	m           *fleet.Manager
	before      BeforeUpdate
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
	as          func(ctx context.Context, c *deviceapi.Client) (*deviceapi.Client, error)
	said        saying
	captioning  atomic.Bool
}

type Options struct {
	Forwarding    Forwarding
	UpdateHealth  time.Duration
	MaxStreams    int
	Log           *slog.Logger
	Policy        Policy
	AppForwarding AppForwarding
	BeforeUpdate  BeforeUpdate
	Browsers      Browsers
	Permissions   Permissions
	// Touch may refuse an input of an open stream; text goes to whatever has the focus.
	Touch func(ctx context.Context, display int, text bool) error
	// Used is told of a display somebody works on over REST, before the phone is.
	Used func(display int)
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
}

func (h *Handler) beforeUpdate(ctx context.Context, what string) error {
	if h.before == nil {
		return nil
	}
	if err := h.before(ctx, what); errors.Is(err, fleet.ErrNoSpace) {
		return Err(err)
	} else if err != nil {
		return huma.Error409Conflict("the backup before the update failed")
	}
	return nil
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
	h := &Handler{m: m, fwd: o.Forwarding, health: o.UpdateHealth, log: o.Log, streams: newLimiter(o.MaxStreams), policy: o.Policy, forwarding: o.AppForwarding, before: o.BeforeUpdate, browsers: o.Browsers, perms: o.Permissions, uninstalled: o.Uninstalled, secrets: o.Secrets, copied: o.Copied, switched: o.Switched, touch: o.Touch, used: o.Used, holder: o.Holder, present: o.Present, excluded: o.Excluded, notice: o.Notice, a11yOn: o.A11yOn, readingOff: o.ReadingOff, repair: o.Repair, reader: o.Reader, code: o.Code, voice: o.Voice, as: o.As, a11ySubs: map[int]int{}, rates: o.FrameRates}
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
	case errors.Is(err, devices.ErrNotFound):
		return huma.Error404NotFound("device not found")
	case errors.Is(err, devices.ErrInvalid), errors.Is(err, deviceapi.ErrInvalid):
		return huma.Error422UnprocessableEntity("invalid request")
	case errors.Is(err, devices.ErrExists):
		return huma.Error409Conflict("already exists")
	case errors.Is(err, devices.ErrShared):
		return huma.Error409Conflict("another phone container runs on this host, whose kernel can run one phone at a time; stop it first")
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
	h.m.Touch()
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	return Err(on(ctx, func(c *deviceapi.Client) error {
		c, err := h.asked(ctx, c)
		if err != nil {
			return err
		}
		return f(ctx, c)
	}))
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
