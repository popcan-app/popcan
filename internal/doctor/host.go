package doctor

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/popcan-app/popcan/internal/devices/docker"
)

type hostProbe struct{ data string }

func Host(dataDir string) Probe { return hostProbe{data: dataDir} }

func (hostProbe) Exists(p string) bool { _, err := os.Stat(p); return err == nil }

func (hostProbe) ReadFile(p string) ([]byte, error) { return os.ReadFile(p) }

func (h hostProbe) ReadData(name string) ([]byte, error) {
	return os.ReadFile(filepath.Join(h.data, name)) //nolint:gosec // the data directory and a fixed name
}

func (hostProbe) LacksInit(p string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	self, _ := os.Hostname()
	return docker.LacksInit(ctx, p, self)
}

func (hostProbe) KeepsProcesses(p string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return docker.KeepsProcesses(ctx, p)
}

func (hostProbe) Dial(p string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	c, err := (&net.Dialer{}).DialContext(ctx, "unix", p)
	if err != nil {
		return err
	}
	return c.Close()
}
