package wire

import (
	"context"
	"errors"
	"fmt"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/serverapps/run"
)

var (
	// ErrAway is an ErrUnavailable: nobody knows what the machine did or does meanwhile.
	ErrAway      = fmt.Errorf("%w: the machine is away", devices.ErrUnavailable)
	ErrClosed    = errors.New("wire: no code is open")
	ErrTerm      = errors.New("wire: a newer main machine gave orders")
	ErrPlacement = errors.New("wire: this is not where it is placed any more")
	ErrProtocol  = errors.New("wire: the machines speak different versions")
	ErrOrder     = errors.New("wire: no such order")
	// ErrUnknown is an order that was cut off. Its answer is lost, so look at the state and order again under a new id.
	ErrUnknown = errors.New("wire: nobody knows how the order ended")
	ErrFull    = errors.New("wire: too many at once")
	// ErrShelf is a machine with backups of others on it, whose owner did not say there that it may be the main one.
	ErrShelf = errors.New("wire: backups lie there, and nobody at that machine allowed this")
)

// refusals go from the special to the general: some of the errors are an ErrUnavailable as well.
var refusals = []struct {
	code string
	err  error
}{
	{"message", ErrMessage},
	{"closed", ErrClosed},
	{"term", ErrTerm},
	{"placement", ErrPlacement},
	{"protocol", ErrProtocol},
	{"order", ErrOrder},
	{"unknown", ErrUnknown},
	{"full", ErrFull},
	{"shelf", ErrShelf},
	{"backup-interrupted", engine.ErrInterrupted},
	{"backup-space", engine.ErrNoSpace},
	{"backup-away", engine.ErrPlaceGone},
	{"backup-refused", engine.ErrRefused},
	{"backup-source", engine.ErrSource},
	{"backup-damaged", engine.ErrDamaged},
	{"backup-memory", engine.ErrMemory},
	{"backup-failed", engine.ErrFailed},
	{"unfinished", devices.ErrUnfinished},
	{"download", devices.ErrDownload},
	{"unsigned", devices.ErrUnsigned},
	{"disk-full", devices.ErrDiskFull},
	{"host", devices.ErrHost},
	{"not-found", devices.ErrNotFound},
	{"exists", devices.ErrExists},
	{"invalid", devices.ErrInvalid},
	{"state", devices.ErrState},
	{"limit", devices.ErrLimit},
	{"app-refused", run.ErrRefused},
	{"app-unavailable", run.ErrUnavailable},
	{"app-invalid", run.ErrInvalid},
	{"app-not-found", run.ErrNotFound},
	{"app-state", run.ErrState},
	{"app-placement", run.ErrPlacement},
	{"app-missing", run.ErrMissing},
	{"app-files", run.ErrFiles},
	{"app-there", run.ErrThere},
	{"app-part", run.ErrPart},
	{appMemory, run.ErrMemory},
	{"app-disk", run.ErrDisk},
	{"app-folder", run.ErrFolder},
	{"app-needs", run.ErrNeeds},
	{"app-database", run.ErrDatabase},
	{"app-before", run.ErrBefore},
	{"app-engine", run.ErrEngine},
	{"app-host", run.ErrHost},
	{"app-registry", run.ErrRegistry},
	{"app-registry-limit", run.ErrRegistryLimit},
	{"app-late", run.ErrLate},
	{"app-away", run.ErrAway},
	{"app-gone", run.ErrGone},
	{"app-left", run.ErrLeft},
	{"unsupported", errors.ErrUnsupported},
	{"cancelled", context.Canceled},
	{"unavailable", devices.ErrUnavailable},
}

const appMemory = "app-memory"

// Refusal is an error on its way to another machine: a code and no words. Missing are the bytes of run.Short.
type Refusal struct {
	Code    string `json:"code"`
	Missing int64  `json:"missing,omitempty"`
}

func (r Refusal) Check() error {
	for _, k := range refusals {
		if k.code == r.Code && (r.Missing == 0 || r.Missing > 0 && k.code == appMemory) {
			return nil
		}
	}
	return ErrMessage
}

// Refuse is unavailable for an error that has no code.
func Refuse(err error) Refusal {
	if short, ok := errors.AsType[run.Short](err); ok {
		return Refusal{Code: appMemory, Missing: max(short.Missing, 0)}
	}
	for _, k := range refusals {
		if errors.Is(err, k.err) {
			return Refusal{Code: k.code}
		}
	}
	return Refusal{Code: "unavailable"}
}

func (r Refusal) Err() error {
	if r.Missing > 0 {
		return run.Short{Missing: r.Missing}
	}
	for _, k := range refusals {
		if k.code == r.Code {
			return k.err
		}
	}
	return devices.ErrUnavailable
}
