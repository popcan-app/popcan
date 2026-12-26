package fleet

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// ErrAway is an ErrNotRunning: the phone goes on, and nobody here reaches it.
var ErrAway = fmt.Errorf("%w: its machine is away", ErrNotRunning)

// errUnsure is a new image that did not come up while its machine did not always answer, so the image may be a good one.
var errUnsure = errors.New("fleet: the machine was away while the new image was checked")

const (
	// awayAfter is how long a machine may be silent before it is called away.
	awayAfter = 30 * time.Second
	// refusedWait is how long nothing is ordered of a machine that listens to somebody else.
	refusedWait = 5 * time.Minute

	AwayLine     = "line"
	AwayVersion  = "version"
	AwayReplaced = "replaced"
	AwayMoved    = "moved"
)

// PhoneAway says that the machine of the phone does not do what this server says.
type PhoneAway struct {
	Since   int64  `json:"since" doc:"In Unix seconds"`
	Machine string `json:"machine,omitempty" doc:"The id of that machine; absent for the one Popcan runs on"`
	Code    string `json:"code" enum:"line,version,replaced,moved" doc:"It does not answer, it needs an update of Popcan, another Popcan gives it orders, or the phone was placed somewhere else"`
}

// Each of the errors of another machine has a rule of its own, and none is a fault of the phone:
//   - wire.ErrAway: nobody knows what it does. It is asked on every tick, and what waits for it goes on then.
//   - wire.ErrProtocol: it did nothing. The same, and it is told apart at once.
//   - wire.ErrUnknown: an order was cut off. The next tick looks how the phone is and orders again. Work on data or the image
//     counts it as a try, as when this server ends in the middle: the work itself may be what ends the machine. So does a
//     start that is cut off right after the machine answered.
//   - wire.ErrTerm, wire.ErrPlacement: it did nothing and will not. It is left alone for refusedWait, unless the owner asks.

// uncertain says that an order may have been carried out, now or later.
func uncertain(err error) bool {
	return errors.Is(err, wire.ErrAway) || errors.Is(err, wire.ErrUnknown)
}

// later says that the same will work once the machine answers.
func later(err error) bool { return uncertain(err) || errors.Is(err, wire.ErrProtocol) }

func dismissed(err error) bool {
	return errors.Is(err, wire.ErrTerm) || errors.Is(err, wire.ErrPlacement)
}

// refused says that the machine answered and did not take the order, so nothing was touched.
func refused(err error) bool { return dismissed(err) || errors.Is(err, wire.ErrProtocol) }

func waits(err error) bool { return later(err) || dismissed(err) }

func goesOn(err error) bool { return later(err) || errors.Is(err, errUnsure) }

// look asks for the phone and notes whether its machine answers.
func (m *Manager) look(ctx context.Context) (devices.Device, error) {
	d, err := m.p.Get(ctx, PhoneID)
	if ctx.Err() == nil {
		m.heard(err)
	}
	return d, err
}

func (m *Manager) heard(err error) {
	line, version := errors.Is(err, wire.ErrAway), errors.Is(err, wire.ErrProtocol)
	m.mu.Lock()
	was := m.gone
	m.outdated = version
	switch {
	case !line && !version:
		m.silent = time.Time{}
	case m.silent.IsZero():
		m.silent = m.now()
	}
	if line {
		m.silences++
	}
	now := m.awayLocked()
	m.gone = now != nil
	m.mu.Unlock()
	switch {
	case !was && now != nil:
		m.log.Warn("the phone's machine is away", "device", PhoneID, "code", now.Code)
	case was && now == nil:
		m.log.Info("the phone's machine is back", "device", PhoneID)
		// The connection waits for its next try, and a new one begins at once.
		m.drop(PhoneID)
		m.wakeUp()
	}
}

// told notes whether the machine takes orders, and answers err.
func (m *Manager) told(err error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case dismissed(err):
		if m.lastTold = m.now(); m.refusal == nil {
			m.refused = m.lastTold
			m.log.Warn("the phone's machine takes no orders from this server", "device", PhoneID, "error", err)
		}
		m.refusal = err
	case err == nil:
		m.refusal = nil
	}
	return err
}

func (m *Manager) away() *PhoneAway {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.awayLocked()
}

func (m *Manager) awayLocked() *PhoneAway {
	if heard, away := m.line(); away {
		if heard.IsZero() {
			heard = m.silent
		}
		if heard.IsZero() {
			heard = m.now()
		}
		return &PhoneAway{Since: heard.Unix(), Code: AwayLine}
	}
	switch {
	case m.outdated:
		return &PhoneAway{Since: m.silent.Unix(), Code: AwayVersion}
	case !m.silent.IsZero() && (m.read.IsZero() || m.now().Sub(m.silent) >= awayAfter):
		return &PhoneAway{Since: m.silent.Unix(), Code: AwayLine}
	case errors.Is(m.refusal, wire.ErrTerm):
		return &PhoneAway{Since: m.refused.Unix(), Code: AwayReplaced}
	case m.refusal != nil:
		return &PhoneAway{Since: m.refused.Unix(), Code: AwayMoved}
	}
	return nil
}

func (m *Manager) mayOrder() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.refusal == nil || m.now().Sub(m.lastTold) >= refusedWait
}

// Look has Run look at the phone now, for a machine that is back.
func (m *Manager) Look() { m.wakeUp() }

// answers says that the machine of the phone spoke last and takes orders.
func (m *Manager) answers() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.silent.IsZero() && m.refusal == nil
}

func (m *Manager) silencesSoFar() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.silences
}

// Arrived is for a phone whose row somebody else changed: where it is, or whether it shall run.
func (m *Manager) Arrived() {
	m.arrivedElsewhere()
	m.resumed.Store(false)
	m.wakeUp()
}

// arrivedElsewhere forgets what was known of the phone at the machine it left.
func (m *Manager) arrivedElsewhere() {
	m.drop(PhoneID)
	m.mu.Lock()
	m.cache, m.read = map[string]devices.Device{}, time.Time{}
	m.silent, m.silences, m.outdated, m.refusal, m.gone = time.Time{}, 0, false, nil, false
	m.checked, m.finished, m.leaving = map[string]revival{}, revival{}, time.Time{}
	m.mu.Unlock()
	m.owesStop.Store(false)
}
