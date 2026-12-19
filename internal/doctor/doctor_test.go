package doctor

import (
	"bytes"
	"context"
	"os"
	"testing"
)

type fake struct {
	paths map[string]bool
	files map[string]string
}

func (f fake) Exists(p string) bool { return f.paths[p] }

func (f fake) ReadFile(p string) ([]byte, error) {
	if v, ok := f.files[p]; ok {
		return []byte(v), nil
	}
	return nil, os.ErrNotExist
}

func TestEvaluate(t *testing.T) {
	good := fake{
		paths: map[string]bool{"/dev/binderfs": true, "/dev/dma_heap/system": true, "/var/run/docker.sock": true, "/sys/fs/cgroup/cgroup.controllers": true},
		files: map[string]string{"/proc/modules": "nft_tproxy 1 0 - Live\n", "/proc/meminfo": "MemTotal: 8388608 kB\nMemAvailable: 8388608 kB\n"},
	}
	var buf bytes.Buffer
	if err := Run(context.Background(), good, &buf); err != nil {
		t.Fatalf("%v\n%s", err, buf.String())
	}
	if err := Run(context.Background(), fake{}, &buf); err == nil {
		t.Fatal("empty host passed")
	}
	for _, r := range Evaluate(fake{}) {
		if r.ID == "" || r.Status == "" {
			t.Fatalf("incomplete result %+v", r)
		}
	}
}

func TestEvaluateBuiltinBinder(t *testing.T) {
	p := fake{
		paths: map[string]bool{"/var/run/docker.sock": true, "/sys/fs/cgroup/cgroup.controllers": true},
		files: map[string]string{
			"/proc/devices":     "Character devices:\n242 binder\n",
			"/proc/filesystems": "nodev\tbinder\n",
			"/proc/modules":     "nft_tproxy 1 0 - Live\n",
			"/proc/meminfo":     "MemTotal: 8388608 kB\nMemAvailable: 8388608 kB\n",
		},
	}
	var buf bytes.Buffer
	if err := Run(context.Background(), p, &buf); err != nil {
		t.Fatalf("%v\n%s", err, buf.String())
	}
}

func TestMemory(t *testing.T) {
	cases := []struct {
		name, meminfo, overcommit string
		want                      Status
	}{
		{"1 GiB with half of it as zram never boots", "MemTotal: 988496 kB\nMemAvailable: 637660 kB\nSwapTotal: 494244 kB\n", "0", Fail},
		{"1 GiB with overcommit always is only short", "MemTotal: 988496 kB\nMemAvailable: 637660 kB\nSwapTotal: 494244 kB\n", "1", Warn},
		{"2 GiB with zram runs with a warning", "MemTotal: 2018912 kB\nMemAvailable: 1607492 kB\nSwapTotal: 1009452 kB\n", "0", Warn},
		{"2 GiB without swap still boots", "MemTotal: 2018912 kB\nMemAvailable: 1607492 kB\nSwapTotal: 0 kB\n", "0", Warn},
		{"4 GiB is fine", "MemTotal: 4002584 kB\nMemAvailable: 3248024 kB\nSwapTotal: 2001288 kB\n", "0", OK},
		{"no meminfo", "", "0", Warn},
	}
	for _, c := range cases {
		files := map[string]string{"/proc/sys/vm/overcommit_memory": c.overcommit + "\n"}
		if c.meminfo != "" {
			files["/proc/meminfo"] = c.meminfo
		}
		for _, r := range Evaluate(fake{files: files}) {
			if r.ID == "memory" && r.Status != c.want {
				t.Errorf("%s: got %s (%s), want %s", c.name, r.Status, r.Detail, c.want)
			}
		}
	}
}
