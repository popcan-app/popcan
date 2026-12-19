package fleet

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/store/db"
)

type Mode string

const (
	ModeEco      Mode = "eco"
	ModeAlwaysOn Mode = "always-on"
	ModeOnDemand Mode = "on-demand"
)

type Prefs struct {
	Mode         Mode   `json:"mode" enum:"eco,always-on,on-demand"`
	IdleMinutes  int    `json:"idleMinutes" minimum:"0" maximum:"1440" doc:"Minutes without viewers, leases or input before an eco or on-demand device is stopped; 0 never"`
	KeyboardMode string `json:"keyboardMode" enum:"device,passthrough"`
	Camera       string `json:"camera" enum:"back,front,both"`
	CameraMode   string `json:"cameraMode" enum:"test-card,none,file,live"`
	Grants       string `json:"grantPermissions" enum:"default,all,off" doc:"Whether Popcan grants this device's apps their permissions: as the server's setting, always or never"`
	WakeForPush  Wake   `json:"wakeForPush" enum:"off,every15,every30,every60" doc:"How often a stopped eco or on-demand device starts for a while so its apps receive what arrived while it slept"`
	WakeMinutes  int    `json:"wakeMinutes" minimum:"1" maximum:"30" doc:"Minutes a device woken for notifications stays up after it is ready"`
}

type PrefsPatch struct {
	Mode         *Mode
	IdleMinutes  *int
	KeyboardMode *string
	Camera       *string
	CameraMode   *string
	Grants       *string
	WakeForPush  *Wake
	WakeMinutes  *int
}

func DefaultPrefs() Prefs {
	return Prefs{Mode: ModeAlwaysOn, IdleMinutes: 30, KeyboardMode: "device", Camera: "back", CameraMode: "test-card", WakeForPush: WakeEvery30, WakeMinutes: 3, Grants: "default"}
}

func (p Prefs) Valid() bool {
	switch p.Mode {
	case ModeEco, ModeAlwaysOn, ModeOnDemand:
	default:
		return false
	}
	switch p.Camera {
	case "back", "front", "both":
	default:
		return false
	}
	switch p.CameraMode {
	case "test-card", "none", "file", "live":
	default:
		return false
	}
	switch p.Grants {
	case "default", "all", "off":
	default:
		return false
	}
	if _, ok := wakeEvery[p.WakeForPush]; !ok || p.WakeMinutes < 1 || p.WakeMinutes > 30 {
		return false
	}
	return p.IdleMinutes >= 0 && p.IdleMinutes <= 1440 && (p.KeyboardMode == "device" || p.KeyboardMode == "passthrough")
}

func (p Prefs) apply(x PrefsPatch) Prefs {
	if x.Mode != nil {
		p.Mode = *x.Mode
	}
	if x.IdleMinutes != nil {
		p.IdleMinutes = *x.IdleMinutes
	}
	if x.KeyboardMode != nil {
		p.KeyboardMode = *x.KeyboardMode
	}
	if x.Camera != nil {
		p.Camera = *x.Camera
	}
	if x.CameraMode != nil {
		p.CameraMode = *x.CameraMode
	}
	if x.Grants != nil {
		p.Grants = *x.Grants
	}
	if x.WakeForPush != nil {
		p.WakeForPush = *x.WakeForPush
	}
	if x.WakeMinutes != nil {
		p.WakeMinutes = *x.WakeMinutes
	}
	return p
}

func prefsOf(r db.DevicePref) Prefs {
	return Prefs{Mode: Mode(r.Mode), IdleMinutes: int(r.IdleMinutes), KeyboardMode: r.KeyboardMode, Camera: r.Camera, CameraMode: r.CameraMode, WakeForPush: Wake(r.WakeForPush), WakeMinutes: int(r.WakeMinutes), Grants: r.GrantPermissions}
}

func (m *Manager) Prefs(ctx context.Context) (Prefs, error) {
	if _, err := m.row(ctx); err != nil {
		return Prefs{}, err
	}
	r, err := m.q.GetDevicePrefs(ctx, PhoneID)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultPrefs(), nil
	}
	if err != nil {
		return Prefs{}, err
	}
	return prefsOf(r), nil
}

func (m *Manager) SetPrefs(ctx context.Context, x PrefsPatch) (Prefs, error) {
	p, err := m.Prefs(ctx)
	if err != nil {
		return Prefs{}, err
	}
	p = p.apply(x)
	if !p.Valid() {
		return Prefs{}, devices.ErrInvalid
	}
	err = m.q.UpsertDevicePrefs(ctx, db.UpsertDevicePrefsParams{
		DeviceID: PhoneID, Mode: string(p.Mode), IdleMinutes: int64(p.IdleMinutes), KeyboardMode: p.KeyboardMode,
		Camera: p.Camera, CameraMode: p.CameraMode, WakeForPush: string(p.WakeForPush), WakeMinutes: int64(p.WakeMinutes), GrantPermissions: p.Grants, UpdatedAt: m.now().Unix(),
	})
	if err != nil {
		return Prefs{}, err
	}
	m.Touch()
	return p, nil
}

type activity struct {
	last    time.Time
	viewers int
}

func (m *Manager) Touch() {
	m.act.Lock()
	defer m.act.Unlock()
	a := m.activity[PhoneID]
	a.last = m.now()
	m.activity[PhoneID] = a
}

func (m *Manager) Watch() func() {
	m.act.Lock()
	a := m.activity[PhoneID]
	a.viewers++
	a.last = m.now()
	m.activity[PhoneID] = a
	m.act.Unlock()
	var done bool
	return func() {
		m.act.Lock()
		defer m.act.Unlock()
		if done {
			return
		}
		done = true
		a := m.activity[PhoneID]
		a.viewers--
		a.last = m.now()
		m.activity[PhoneID] = a
	}
}

// Viewers counts who watches the phone's screen now.
func (m *Manager) Viewers() int {
	m.act.Lock()
	defer m.act.Unlock()
	return m.activity[PhoneID].viewers
}

func IdleExpired(p Prefs, last time.Time, viewers, leases int, now time.Time) bool {
	if p.Mode == ModeAlwaysOn || p.IdleMinutes <= 0 || viewers > 0 || leases > 0 {
		return false
	}
	return !last.IsZero() && now.Sub(last) >= time.Duration(p.IdleMinutes)*time.Minute
}

func (m *Manager) SleepIdle(ctx context.Context, leases func() int) bool {
	p, err := m.Prefs(ctx)
	if err != nil || p.Mode == ModeAlwaysOn {
		return false
	}
	now := m.now()
	m.mu.Lock()
	d, ok := m.cache[PhoneID]
	m.mu.Unlock()
	if !ok || d.State != devices.Running || m.inWindow(PhoneID) {
		return false
	}
	m.act.Lock()
	a, seen := m.activity[PhoneID]
	if !seen {
		a.last = now
		m.activity[PhoneID] = a
	}
	m.act.Unlock()
	n := 0
	if leases != nil {
		n = leases()
	}
	if !IdleExpired(p, a.last, a.viewers, n, now) {
		return false
	}
	if err := m.Stop(ctx); err != nil {
		m.log.Warn("idle device did not stop", "device", PhoneID)
		return false
	}
	m.act.Lock()
	delete(m.activity, PhoneID)
	m.act.Unlock()
	m.log.Info("idle device stopped", "device", PhoneID)
	return true
}
