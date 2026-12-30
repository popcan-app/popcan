package docker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
)

const (
	swapHead = "Filename\t\t\t\tType\t\tSize\t\tUsed\t\tPriority\n"
	swapZram = "/dev/zram0                              partition\t12582912\t0\t\t100\n"
	swapDisk = "/swapfile                               file\t\t2097152\t0\t\t-2\n"
)

func TestAPhoneWithALimitGetsAShareOfZramAndNoDisk(t *testing.T) {
	t.Parallel()
	f, hs := startFake(t)
	f.podman = true
	proc := t.TempDir()
	machine := func(swaps string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(proc, "swaps"), []byte(swapHead+swaps), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := provider(hs.URL, func(c *Config) { c.Proc = proc })
	ctx := t.Context()
	limits := func(what string, memory, swap int64) {
		t.Helper()
		if hc := f.containers["popcan-dswap"].Config.HostConfig; hc.Memory != memory<<20 || hc.MemorySwap != (memory+swap)<<20 {
			t.Fatal(what, hc.Memory>>20, hc.MemorySwap>>20)
		}
	}
	machine(swapZram)
	spec := devices.Spec{ID: "dswap", Name: "Swap", Kind: devices.Phone, SidecarToken: testToken, Resources: devices.Resources{CPUMillis: 4000, MemoryMiB: 4096}}
	if _, err := p.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	limits("made", 4096, 2048)
	if hc := f.containers["popcan-dswap-sidecar"].Config.HostConfig; hc.MemorySwap != hc.Memory {
		t.Fatal("the sidecar got swap", hc.MemorySwap)
	}

	machine(swapDisk + swapZram)
	if err := p.Start(ctx, "dswap"); err != nil {
		t.Fatal(err)
	}
	limits("started beside a disk", 4096, 0)

	p.lookAtSwap(ctx)
	machine(swapZram)
	p.lookAtSwap(ctx)
	limits("zram alone again", 4096, 2048)
	n := f.updates
	if p.lookAtSwap(ctx); f.updates != n {
		t.Fatal("the engine was asked for nothing")
	}

	if err := p.Update(ctx, "dswap", devices.Resources{CPUMillis: 2000, MemoryMiB: 3072}); err != nil {
		t.Fatal(err)
	}
	limits("a new limit", 3072, 1536)
	if d, err := p.Get(ctx, "dswap"); err != nil || d.Resources != (devices.Resources{CPUMillis: 2000, MemoryMiB: 3072}) {
		t.Fatal(d.Resources, err)
	}

	machine("")
	f.failUpdate = true
	p.lookAtSwap(ctx)
	limits("the engine refuses", 3072, 1536)
	f.failUpdate = false
	p.lookAtSwap(ctx)
	limits("zram has gone", 3072, 0)

	machine(swapZram)
	if err := p.Start(ctx, "dswap"); err != nil {
		t.Fatal(err)
	}
	limits("started while zram was there", 3072, 1536)
	machine("")
	p.lookAtSwap(ctx)
	limits("zram came and went between two looks", 3072, 0)
}

func TestAPhoneWithoutALimitIsNotTouchedForSwap(t *testing.T) {
	t.Parallel()
	f, hs := startFake(t)
	p := provider(hs.URL, func(c *Config) { c.Proc = "testdata/noswap" })
	if _, err := p.Create(t.Context(), devices.Spec{ID: "dfree", Name: "Free", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	if p.lookAtSwap(t.Context()); f.updates != 0 {
		t.Fatal(f.updates)
	}
}
