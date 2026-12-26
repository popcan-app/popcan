// Package deviceerr turns the errors of the device API into those of agenttools: the one table for the phone's screen and its web pages.
package deviceerr

import (
	"errors"
	"fmt"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
)

var own = []error{
	agenttools.ErrNotFound, agenttools.ErrInvalid, agenttools.ErrUnsupported, agenttools.ErrTooLarge, agenttools.ErrUnavailable,
	agenttools.ErrDenied, agenttools.ErrLease, agenttools.ErrRejected,
}

var codes = map[string]error{
	"excluded":       agenttools.ErrKept,
	"reading_off":    agenttools.ErrReadingOff,
	"not_found":      agenttools.ErrNotFound,
	"bad_params":     agenttools.ErrInvalid,
	"invalid_params": agenttools.ErrInvalid,
	"too_large":      agenttools.ErrTooLarge,
	"unsupported":    agenttools.ErrUnsupported,
	"unknown_method": agenttools.ErrUnsupported,
	"disabled":       agenttools.ErrUnsupported,
	"no_editor":      agenttools.ErrNoField,

	"too_many_windows": fmt.Errorf("%w: the browser takes no more windows and none of the open ones may be closed; use a display that has a browser window, or close one", agenttools.ErrRejected),
}

// Map answers err as an error of agenttools. What it does not know is ErrUnavailable, joined with err.
func Map(err error) error {
	if err == nil {
		return nil
	}
	for _, k := range own {
		if errors.Is(err, k) {
			return err
		}
	}
	switch {
	case errors.Is(err, devices.ErrNotFound):
		return agenttools.ErrNotFound
	case errors.Is(err, deviceapi.ErrInvalid):
		return agenttools.ErrInvalid
	}
	code := deviceapi.Code(err)
	if code == "rejected" {
		return Refused(err, "nothing on the display took the action")
	}
	if k, ok := codes[code]; ok {
		return k
	}
	return errors.Join(agenttools.ErrUnavailable, err)
}

// Element is Map for an action on an element named by a selector: there the device's timeout means that no such
// element came to the screen.
func Element(err error) error {
	if deviceapi.Code(err) == "timeout" {
		return fmt.Errorf("%w: no such element came to the screen in time, or it stayed disabled or moving; read the screen", agenttools.ErrNotFound)
	}
	return Map(err)
}

// Refused is ErrRejected with the window that covers the point, or else with why.
func Refused(err error, why string) error {
	if e, ok := errors.AsType[*deviceapi.Error](err); ok && e.Obscured != nil {
		why = obscured(e.Obscured)
	}
	return fmt.Errorf("%w: %s", agenttools.ErrRejected, why)
}

func obscured(o *deviceapi.Obscured) string {
	if o.UID%100000 >= 10000 {
		by := fmt.Sprintf("a window of uid %d", o.UID)
		if o.Package != "" {
			by = fmt.Sprintf("a window of %s (uid %d)", o.Package, o.UID)
		}
		return "Android dropped the touch because " + by + " covers that point: read the screen before acting again"
	}
	by := fmt.Sprintf("a system window (uid %d)", o.UID)
	if o.Window != "" {
		by = fmt.Sprintf("the system window %q (uid %d)", o.Window, o.UID)
	}
	return "Android dropped the touch because " + by + " covers that point: read the screen before acting again"
}
