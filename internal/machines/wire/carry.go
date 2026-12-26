package wire

import (
	"path"
	"strings"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	// JobID begins the ids of the jobs of the main machine.
	JobID = "sjob_"

	maxDeep = 64
	maxHeld = 128
)

// Carry is one side of a copy between machines. PhoneCarry and AppCarry make its container and lend its socket to
// PortCopies of the main machine until the job is over there; PhoneCarryEnd and AppCarryEnd remove it. The order ends when
// the container is up, and the same one again finds it.
type Carry devices.Carry

func (c *Carry) ok() bool {
	if c == nil {
		return true
	}
	if !ids.Valid(c.Job, JobID) || c.Side != devices.Give && c.Side != devices.Take || len(c.Deep) > maxDeep || c.Part < 0 || c.Part >= maxDeep || len(c.Drop) > maxDeep {
		return false
	}
	for _, d := range c.Deep {
		if d != "." && !inside(d) {
			return false
		}
	}
	for _, d := range c.Drop {
		if !inside(d) {
			return false
		}
	}
	return true
}

func inside(d string) bool {
	return d != "" && d != "." && d != ".." && len(d) <= 512 && word(d, 512) && path.Clean(d) == d && !path.IsAbs(d) && !strings.HasPrefix(d, "../") && !strings.HasPrefix(d, "-")
}

func vault(b *Backup, n need) bool {
	if n&(needAppSave|needAppBring) == 0 {
		return b == nil
	}
	if n&needAppSave != 0 {
		return b != nil && b.check(needSave)
	}
	return b != nil && b.check(needBring)
}

// Held is what a machine has for the main one: where the phone and the apps are according to it. A placement that is
// lower than the one of the main machine is an old side, and a higher one means that the main machine forgot something.
type Held struct {
	Phones []HeldPhone `json:"phones"`
	Apps   []HeldApp   `json:"apps"`
}

type HeldPhone struct {
	ID string `json:"id"`
	// Data is the name of the data, empty for data without one.
	Data      string        `json:"data"`
	Placement int64         `json:"placement"`
	State     devices.State `json:"state"`
	Trial     bool          `json:"trial"`
	// Half is data that a copy did not finish, so no phone.
	Half bool `json:"half"`
}

type HeldApp struct {
	App       string    `json:"app"`
	Placement int64     `json:"placement"`
	Plan      string    `json:"plan"`
	State     run.State `json:"state"`
	Trial     bool      `json:"trial"`
}

func (h *Held) ok() bool {
	if h == nil {
		return true
	}
	if len(h.Phones) > maxHeld || len(h.Apps) > maxHeld {
		return false
	}
	seen := map[string]bool{}
	for _, p := range h.Phones {
		if seen["phone:"+p.ID] || !devices.ValidID(p.ID) || p.Data != "" && !devices.ValidID(p.Data) || p.Placement < 0 || !word(string(p.State), 16) {
			return false
		}
		seen["phone:"+p.ID] = true
	}
	for _, a := range h.Apps {
		if seen["app:"+a.App] || !spec.ValidApp(a.App) || a.Placement < 0 || a.Plan != "" && len(a.Plan) != 64 || !word(a.Plan, 64) || !word(string(a.State), 16) {
			return false
		}
		seen["app:"+a.App] = true
	}
	return true
}
