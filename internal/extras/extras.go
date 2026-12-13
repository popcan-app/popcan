package extras

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	WantInstall = "install"
	WantUpdate  = "update"
	WantRemove  = "remove"

	StateUnknown      = "unknown"
	StateAbsent       = "absent"
	StatePending      = "pending"
	StateInstalling   = "installing"
	StateRemoving     = "removing"
	StateInstalled    = "installed"
	StateNeedsRestart = "needsRestart"
	StateBroken       = "broken"

	indexFresh = 6 * time.Hour
	pollEvery  = 15 * time.Second
)

var (
	ErrUnknown = errors.New("extras: unknown extra")
	ErrConsent = errors.New("extras: consent to the current warning is required")
	ErrOwner   = errors.New("extras: only the owner can do this")
	ErrSigner  = errors.New("extras: not signed by the pinned signer")
)

type Fleet interface {
	Get(ctx context.Context, id string) (fleet.Device, error)
	Restart(ctx context.Context, id string) error
	Do(ctx context.Context, id string, f func(*deviceapi.Client) error) error
	Upload(ctx context.Context, id string, h deviceapi.UploadHeader, body io.Reader) (deviceapi.UploadResult, error)
	Subscribe(ctx context.Context, id string) (<-chan deviceapi.Event, func(), error)
	Hold(id string) func()
}

type Repos interface {
	Index(ctx context.Context, base string, wanted map[string]bool) (map[string][]appupdates.Version, error)
	Fetch(ctx context.Context, base string, v appupdates.Version) (io.ReadCloser, error)
}

type Recorder interface {
	Record(ctx context.Context, actor, action, target string, status int) error
}

type Options struct {
	Fleet        Fleet
	Repos        Repos
	Queries      *db.Queries
	Audit        Recorder
	Now          func() time.Time
	Log          *slog.Logger
	ReadyWait    time.Duration
	ReadyPoll    time.Duration
	Poll         time.Duration
	BeforeUpdate func(ctx context.Context, device, what string) error
}

type Version struct {
	VersionName string `json:"versionName,omitempty"`
	VersionCode int64  `json:"versionCode"`
}

type PackageState struct {
	Package       string `json:"package"`
	Installed     bool   `json:"installed"`
	VersionName   string `json:"versionName,omitempty"`
	VersionCode   int64  `json:"versionCode,omitempty"`
	System        string `json:"system,omitempty" enum:"pending-install,active,pending-remove" doc:"State of the package as a user system package"`
	UpdatedOnData bool   `json:"updatedOnData,omitempty"`
}

type Status struct {
	Name        string         `json:"name" enum:"microg,aurora"`
	State       string         `json:"state" enum:"unknown,absent,pending,installing,removing,installed,needsRestart,broken"`
	Packages    []PackageState `json:"packages"`
	VersionName string         `json:"versionName,omitempty"`
	VersionCode int64          `json:"versionCode,omitempty"`
	Update      *Version       `json:"update,omitempty" doc:"A newer version by the pinned signer, from the last check of the source"`
	Problems    []string       `json:"problems" enum:"missing,notSystem,notPrivileged,signatureOff,notGranted,signer,systemDisabled,access"`
	Error       string         `json:"error,omitempty" enum:"signer,sourceSigner,source,download,checksum,install,signatures,unsupported,restart,remove,backup,timeout,failed" doc:"Code of the last failed attempt"`
	Want        string         `json:"want,omitempty" enum:"install,update,remove"`
	Warning     int            `json:"warning" doc:"Version of the warning the owner must accept to install or update"`
	Consent     int            `json:"consent" doc:"Version of the warning the owner last accepted for this device"`
}

type latest struct {
	at       time.Time
	versions map[string]appupdates.Version
	busy     bool
}

type Service struct {
	o   Options
	cat []Extra

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	running map[string]string
	latest  map[string]*latest
	index   singleflight.Group
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.ReadyWait <= 0 {
		o.ReadyWait = 5 * time.Minute
	}
	if o.ReadyPoll <= 0 {
		o.ReadyPoll = readyPoll
	}
	if o.Poll <= 0 {
		o.Poll = pollEvery
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{o: o, cat: Catalog(), ctx: ctx, cancel: cancel, running: map[string]string{}, latest: map[string]*latest{}}
}

func (s *Service) Close() error {
	s.cancel()
	s.wg.Wait()
	return nil
}

func (s *Service) extra(name string) (Extra, bool) {
	i := slices.IndexFunc(s.cat, func(x Extra) bool { return x.Name == name })
	if i < 0 {
		return Extra{}, false
	}
	return s.cat[i], true
}

func (s *Service) Check(names []string, consent map[string]int) error {
	seen := map[string]bool{}
	for _, n := range names {
		x, ok := s.extra(n)
		if !ok || seen[n] {
			return ErrUnknown
		}
		seen[n] = true
		if consent[n] != x.Warning {
			return ErrConsent
		}
	}
	return nil
}

func (s *Service) Request(ctx context.Context, device, name, want string, consent int, actor string) error {
	x, ok := s.extra(name)
	if !ok {
		return ErrUnknown
	}
	if want == WantRemove {
		consent = 0
	} else if consent != x.Warning {
		return ErrConsent
	}
	seq, err := s.o.Queries.DeviceExtraWant(ctx, db.DeviceExtraWantParams{Device: device, Extra: name, Want: want, Consent: int64(consent), UpdatedAt: s.o.Now().Unix()})
	if err != nil {
		return err
	}
	if want != WantRemove && s.o.Audit != nil {
		if err := s.o.Audit.Record(ctx, actor, "extras-consent."+x.Name+".v"+strconv.Itoa(x.Warning), device, 200); err != nil {
			_ = s.finish(device, name, seq, "")
			return err
		}
	}
	s.kick(device)
	return nil
}

func (s *Service) CheckCreate(ctx context.Context, names []string, consent map[string]int) error {
	if len(names) == 0 {
		return nil
	}
	if _, err := Owner(ctx); err != nil {
		return err
	}
	return APIErr(s.Check(names, consent))
}

func (s *Service) Plan(ctx context.Context, device string, names []string, consent map[string]int) error {
	actor, err := Owner(ctx)
	if err != nil {
		return err
	}
	for _, x := range s.cat {
		if slices.Contains(names, x.Name) {
			if err := s.Request(ctx, device, x.Name, WantInstall, consent[x.Name], actor); err != nil {
				return APIErr(err)
			}
		}
	}
	return nil
}

func (s *Service) Forget(ctx context.Context, device string) error {
	return s.o.Queries.DeviceExtraForget(ctx, device)
}

func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(s.o.Poll)
	defer t.Stop()
	for {
		s.resume(ctx)
		select {
		case <-ctx.Done():
			return
		case <-s.ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) resume(ctx context.Context) {
	rows, err := s.o.Queries.DeviceExtraWanted(ctx)
	if err != nil {
		return
	}
	for _, r := range rows {
		if d, err := s.o.Fleet.Get(ctx, r.Device); err == nil && d.State == devices.Running {
			s.kick(r.Device)
		}
	}
}

func (s *Service) kick(device string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, busy := s.running[device]; busy || s.ctx.Err() != nil {
		return
	}
	s.running[device] = ""
	s.wg.Go(func() { s.drain(device) })
}

func (s *Service) setRunning(device, what string) {
	s.mu.Lock()
	s.running[device] = what
	s.mu.Unlock()
}

func (s *Service) drain(device string) {
	defer func() {
		s.mu.Lock()
		delete(s.running, device)
		s.mu.Unlock()
	}()
	defer s.o.Fleet.Hold(device)()
	var r db.DeviceExtra
	defer func() {
		if p := recover(); p != nil {
			s.o.Log.Error("extras job panicked", "device", device, "extra", r.Extra)
			if r.Want != "" {
				_ = s.finish(device, r.Extra, r.Seq, "failed")
			}
		}
	}()
	done := map[string]bool{}
	for s.ctx.Err() == nil {
		rows, err := s.o.Queries.DeviceExtraList(s.ctx, device)
		if err != nil {
			return
		}
		key := func(r db.DeviceExtra) string { return r.Extra + ":" + strconv.FormatInt(r.Seq, 10) }
		r = db.DeviceExtra{}
		var x Extra
		for _, c := range s.cat {
			i := slices.IndexFunc(rows, func(r db.DeviceExtra) bool { return r.Extra == c.Name && r.Want != "" && !done[key(r)] })
			if i >= 0 {
				r, x = rows[i], c
				break
			}
		}
		if r.Want == "" {
			return
		}
		done[key(r)] = true
		if !s.up(device) {
			return
		}
		s.setRunning(device, r.Extra+":"+r.Want)
		err = s.run(s.ctx, device, x, r.Want)
		s.setRunning(device, "")
		if errors.Is(err, errNotReady) || err != nil && !s.up(device) {
			return
		}
		if err != nil {
			attrs := []any{"device", device, "extra", x.Name, "action", r.Want, "code", errorCode(err)}
			if se, ok := errors.AsType[*signerError](err); ok {
				attrs = append(attrs, "package", se.pkg, "signers", se.signers, "pinned", x.Signer)
			}
			s.o.Log.Warn("extra not applied", attrs...)
		}
		_ = s.finish(device, r.Extra, r.Seq, errorCode(err))
	}
}

func (s *Service) up(device string) bool {
	d, err := s.o.Fleet.Get(s.ctx, device)
	return err == nil && d.State == devices.Running
}

func (s *Service) finish(device, extra string, seq int64, code string) error {
	return s.o.Queries.DeviceExtraDone(context.WithoutCancel(s.ctx), db.DeviceExtraDoneParams{Error: code, UpdatedAt: s.o.Now().Unix(), Device: device, Extra: extra, Seq: seq})
}

func (s *Service) busy(device string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running[device]
}
