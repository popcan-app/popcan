package fleet

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

const faultWait = 5 * time.Second

// PhoneFault says why a phone the owner wants on is not up.
type PhoneFault struct {
	Code   string   `json:"code,omitempty" enum:"host,engine,refused,memory,exited,silent,download,space,signature" doc:"Absent while the phone is up, at work or turned off by the owner, and while its machine is away"`
	Exit   int      `json:"exit,omitempty" doc:"The exit code of the phone's container"`
	Reason string   `json:"reason,omitempty" doc:"The container engine's own words for not starting it"`
	Lines  []string `json:"lines" doc:"The last lines the phone's container wrote"`
}

// Fault asks the container engine, so it is for whoever looks at a phone that is not up, not for every look at it.
func (m *Manager) Fault(ctx context.Context) (PhoneFault, error) {
	out := PhoneFault{Lines: []string{}}
	r, err := m.row(ctx)
	if err != nil {
		return out, err
	}
	if r.State != desiredRunning || !m.idle(r) || m.ready(PhoneID) || m.away() != nil {
		return out, nil
	}
	m.mu.Lock()
	failed, fetching := m.startErr, m.stopFetch != nil
	if d := m.download; failed == nil && d != nil && d.State == DownloadFailed {
		switch d.Code {
		case "space":
			failed = devices.ErrDiskFull
		case "signature":
			failed = devices.ErrUnsigned
		default:
			failed = devices.ErrDownload
		}
	}
	m.mu.Unlock()
	if fetching {
		return out, nil
	}
	var f devices.Fault
	if p, ok := m.p.(devices.FaultReader); ok {
		asked, cancel := context.WithTimeout(ctx, m.faultWait)
		defer cancel()
		switch f, err = p.Fault(asked, PhoneID); {
		case errors.Is(err, devices.ErrNotFound) && failed == nil:
			return out, nil
		case errors.Is(err, devices.ErrNotFound):
		case ctx.Err() != nil:
			return out, ctx.Err()
		case waits(err):
			return out, nil
		case err != nil:
			out.Code = "engine"
			return out, nil
		}
	}
	// Until Run has taken the phone up, a container that is off was not started yet: it is new, or the host was off.
	if failed == nil && !f.Running && !m.resumed.Load() {
		return out, nil
	}
	if f.Lines != nil {
		out.Lines = f.Lines
	}
	switch {
	case f.Running && failed == nil:
		out.Code = "silent"
	case errors.Is(failed, devices.ErrHost):
		out.Code = "host"
	case errors.Is(failed, devices.ErrDownload):
		out.Code = "download"
	case errors.Is(failed, devices.ErrUnsigned):
		out.Code = "signature"
	case errors.Is(failed, devices.ErrDiskFull):
		out.Code = "space"
	case f.Refused != "":
		out.Code, out.Reason = "refused", f.Refused
	case f.Memory:
		out.Code = "memory"
	case failed != nil:
		out.Code = "engine"
	default:
		out.Code, out.Exit = "exited", f.Exit
	}
	return out, nil
}

// arrived forgets that an earlier download failed: the image is here.
func (m *Manager) arrived() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.arrivedLocked()
}

func (m *Manager) arrivedLocked() {
	if notFetched(m.startErr) {
		m.startErr = nil
	}
}

// Say is the fault in one sentence for the host checks.
func (f PhoneFault) Say() string {
	switch f.Code {
	case "":
		return ""
	case "host":
		return "the phone does not start: the host has no binder devices for it; popcan doctor says how to mend that"
	case "download":
		return "the phone does not start: its Android could not be downloaded; Popcan tries again by itself"
	case "space":
		return "the phone does not start: the disk is too full for its Android"
	case "signature":
		return "the phone does not start: the signature of its Android does not fit, so Popcan did not fetch it"
	case "engine":
		return "the phone does not start: the container engine did not start it or does not answer"
	case "refused":
		return "the phone does not start: the container engine says: " + f.Reason
	case "memory":
		return "the phone stopped because its memory ran out"
	case "silent":
		return "the phone's container runs, and Android in it does not answer yet; if that lasts for minutes, the last lines on the phone's page may say why"
	}
	return fmt.Sprintf("the phone stopped by itself with exit code %d", f.Exit)
}
