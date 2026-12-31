package fritzbox

import (
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/telephony"
)

// Fault is why the box did not do something, in words of a closed list.
type Fault string

const (
	FaultAddress        Fault = "address"
	FaultAway           Fault = "away"
	FaultCertificate    Fault = "certificate"
	FaultApps           Fault = "apps-off"
	FaultAuth           Fault = "auth"
	FaultSignInBlocked  Fault = "sign-in-blocked"
	FaultRights         Fault = "rights"
	FaultOld            Fault = "old"
	FaultBox            Fault = "box"
	FaultRefused        Fault = "refused"
	FaultInput          Fault = "input"
	FaultNoSMS          Fault = "no-sms"
	FaultPhonesFull     Fault = "phones-full"
	FaultUsersFull      Fault = "users-full"
	FaultUserName       Fault = "user-name"
	FaultClock          Fault = "clock"
	FaultCodes          Fault = "codes"
	FaultConfirmOff     Fault = "confirm-off"
	FaultConfirmNobody  Fault = "confirm-nobody"
	FaultConfirmBusy    Fault = "confirm-busy"
	FaultConfirmExpired Fault = "confirm-expired"
	FaultConfirmHeld    Fault = "confirm-held"
	FaultConfirmBlocked Fault = "confirm-blocked"
)

// Faults are all of them.
func Faults() []Fault {
	return []Fault{
		FaultAddress, FaultAway, FaultCertificate, FaultApps, FaultAuth, FaultSignInBlocked, FaultRights, FaultOld, FaultBox, FaultRefused, FaultInput, FaultNoSMS,
		FaultPhonesFull, FaultUsersFull, FaultUserName, FaultClock, FaultCodes, FaultConfirmOff, FaultConfirmNobody, FaultConfirmBusy, FaultConfirmExpired, FaultConfirmHeld, FaultConfirmBlocked,
	}
}

// Error is a fault as an error of telephony. Until is when the box, or Popcan by itself, takes another attempt.
type Error struct {
	Fault Fault
	Until time.Time
	kind  error
}

func (e *Error) Error() string { return "fritzbox: " + string(e.Fault) }
func (e *Error) Unwrap() error { return e.kind }

func fault(f Fault, kind error) error { return &Error{Fault: f, kind: kind} }

func faultUntil(f Fault, kind error, until time.Time) error {
	return &Error{Fault: f, Until: until, kind: kind}
}

// FaultOf reads the fault of an error of this package, FaultBox for any other.
func FaultOf(err error) (Fault, time.Time) {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Fault, e.Until
	}
	if errors.Is(err, telephony.ErrConnect) {
		return FaultAway, time.Time{}
	}
	return FaultBox, time.Time{}
}

// notSent is err for a message that certainly stayed here.
func notSent(err error) error {
	f, until := FaultOf(err)
	switch {
	case errors.Is(err, telephony.ErrUnsure):
		return faultUntil(f, telephony.ErrConnect, until)
	case errors.Is(err, telephony.ErrProvider):
		return faultUntil(f, telephony.ErrRejected, until)
	}
	return err
}

// maySent is err for a message the box may have taken.
func maySent(err error) error {
	f, until := FaultOf(err)
	if errors.Is(err, telephony.ErrAuth) || errors.Is(err, telephony.ErrRejected) || errors.Is(err, telephony.ErrConnect) && !errors.Is(err, telephony.ErrUnsure) {
		return err
	}
	return faultUntil(f, telephony.ErrUnsure, until)
}

const (
	// MaxFailed is after how many failed confirmations Popcan starts no more; the box locks at the third.
	MaxFailed = 2
	// LockedFor is how long the box refuses confirmations after the third failure.
	LockedFor = time.Hour
)

// Tries are the times of confirmations that failed.
type Tries []time.Time

func (t Tries) recent(now time.Time) Tries {
	return slices.DeleteFunc(slices.Clone(t), func(at time.Time) bool { return now.Sub(at) >= LockedFor })
}

// Held says until when no confirmation may be started, the zero time when one may.
func (t Tries) Held(now time.Time) time.Time {
	r := t.recent(now)
	if len(r) < MaxFailed {
		return time.Time{}
	}
	return slices.MinFunc(r, time.Time.Compare).Add(LockedFor)
}

func (t Tries) Failed(now time.Time) Tries {
	r := append(t.recent(now), now)
	return r[max(0, len(r)-MaxFailed-1):]
}

func (t Tries) without(at time.Time) Tries {
	i := slices.IndexFunc(t, func(x time.Time) bool { return x.Unix() == at.Unix() })
	if i < 0 || at.IsZero() {
		return t
	}
	return slices.Delete(slices.Clone(t), i, i+1)
}
