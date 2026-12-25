package doctor

import (
	"testing"

	"github.com/popcan-app/popcan/internal/devices/docker"
)

func TestFitsSaysOnlyWhetherAPhoneCanRun(t *testing.T) {
	t.Parallel()
	good := fake{
		paths: map[string]bool{docker.DefaultSocket: true},
		files: map[string]string{"/proc/devices": "Character devices:\n511 binder\n", "/proc/meminfo": "MemTotal: 8388608 kB\nMemAvailable: 8388608 kB\n"},
	}
	if f := Fits(good, 4, 90<<30, true); !f.OK || !f.Android || !f.Engine || f.Cores != 4 || f.FreeMiB != 90<<10 || f.MemoryMiB == 0 {
		t.Fatalf("%+v", f)
	}
	if f := Fits(good, 4, 1<<30, true); f.OK || f.Disk {
		t.Fatalf("a full disk: %+v", f)
	}
	if f := Fits(good, 4, 0, false); !f.OK || f.FreeMiB != 0 {
		t.Fatalf("an unknown disk: %+v", f)
	}
	if f := Fits(fake{}, 1, 90<<30, true); f.OK || f.Android || f.Engine {
		t.Fatalf("a bare host: %+v", f)
	}
}
