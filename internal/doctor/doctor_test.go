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
		files: map[string]string{"/proc/modules": "nft_tproxy 1 0 - Live\n", "/proc/meminfo": "MemTotal: 1\nMemAvailable: 8388608 kB\n"},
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
			"/proc/meminfo":     "MemTotal: 1\nMemAvailable: 8388608 kB\n",
		},
	}
	var buf bytes.Buffer
	if err := Run(context.Background(), p, &buf); err != nil {
		t.Fatalf("%v\n%s", err, buf.String())
	}
}
