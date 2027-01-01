package fleet

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/store/db"
)

type Prefs struct {
	KeyboardMode string `json:"keyboardMode" enum:"device,passthrough"`
	Camera       string `json:"camera" enum:"back,front,both"`
	CameraMode   string `json:"cameraMode" enum:"test-card,none,file,live"`
	Grants       string `json:"grantPermissions" enum:"default,all,off" doc:"Whether Popcan grants this device's apps their permissions: as the server's setting, always or never"`
}

type PrefsPatch struct {
	KeyboardMode *string
	Camera       *string
	CameraMode   *string
	Grants       *string
}

func DefaultPrefs() Prefs {
	return Prefs{KeyboardMode: "passthrough", Camera: "back", CameraMode: "test-card", Grants: "default"}
}

func (p Prefs) Valid() bool {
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
	return p.KeyboardMode == "device" || p.KeyboardMode == "passthrough"
}

func (p Prefs) apply(x PrefsPatch) Prefs {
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
	return p
}

func prefsOf(r db.DevicePref) Prefs {
	return Prefs{KeyboardMode: r.KeyboardMode, Camera: r.Camera, CameraMode: r.CameraMode, Grants: r.GrantPermissions}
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
		DeviceID: PhoneID, KeyboardMode: p.KeyboardMode,
		Camera: p.Camera, CameraMode: p.CameraMode, GrantPermissions: p.Grants, UpdatedAt: m.now().Unix(),
	})
	if err != nil {
		return Prefs{}, err
	}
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

// WatchDisplay is Watch for somebody who looks at one display.
func (m *Manager) WatchDisplay(display int) func() {
	stop := m.Watch()
	m.act.Lock()
	m.watched[display]++
	m.act.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			m.act.Lock()
			if m.watched[display]--; m.watched[display] == 0 {
				delete(m.watched, display)
			}
			m.act.Unlock()
			stop()
		})
	}
}

// Watched are the displays somebody looks at now.
func (m *Manager) Watched() []int {
	m.act.Lock()
	defer m.act.Unlock()
	return slices.Sorted(maps.Keys(m.watched))
}

// Viewers counts who watches the phone's screen now.
func (m *Manager) Viewers() int {
	m.act.Lock()
	defer m.act.Unlock()
	return m.activity[PhoneID].viewers
}

// Used says that somebody watches the phone, or did something on it from outside within the last while.
func (m *Manager) Used(within time.Duration) bool {
	m.act.Lock()
	defer m.act.Unlock()
	a := m.activity[PhoneID]
	return a.viewers > 0 || !a.last.IsZero() && m.now().Sub(a.last) < within
}
