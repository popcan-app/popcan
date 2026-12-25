package doctor

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/binder"
)

func TestTheAdviceFitsTheSystem(t *testing.T) {
	t.Parallel()
	const sock = "/run/podman/podman.sock"
	whole := map[string]string{binder.ProcMisc: "261 binder\n262 hwbinder\n263 vndbinder\n"}
	for name, c := range map[string]struct {
		id             string
		p              fake
		machine, other string
	}{
		"no binder":     {"binder", fake{}, "host/setup.sh", "install.sh"},
		"half a binder": {"binder", fake{files: map[string]string{binder.ProcMisc: "261 binder\n"}}, "host/setup.sh", "install.sh"},
		"no devices":    {"binder", fake{files: whole}, "host/setup.sh", "install.sh"},
		"a shut socket": {"docker", fake{paths: map[string]bool{sock: true}, dial: map[string]error{sock: errors.New("denied")}}, "podman-sock restart", "group access"},
		"no socket":     {"docker", fake{}, "popcan-server", "mount one"},
		"no init":       {"docker", fake{paths: map[string]bool{sock: true}, bare: sock}, "apk add catatonit", "install.sh"},
		"stuck":         {"docker", fake{paths: map[string]bool{sock: true}, stuck: sock}, "kernel's command line", "install.sh"},
	} {
		if r := one(t, c.p, c.id); r.Status == OK || !strings.Contains(r.Detail, c.other) {
			t.Errorf("%s: %+v", name, r)
		}
		here := c.p
		here.paths = map[string]bool{machineFile: true}
		maps.Copy(here.paths, c.p.paths)
		if r := one(t, here, c.id); r.Status == OK || !strings.Contains(r.Detail, c.machine) || strings.Contains(r.Detail, "install.sh") {
			t.Errorf("%s on a machine of host/: %+v", name, r)
		}
	}
}
