package doctor

import (
	"context"
	"net"
	"os"
	"time"
)

type hostProbe struct{}

func Host() Probe { return hostProbe{} }

func (hostProbe) Exists(p string) bool { _, err := os.Stat(p); return err == nil }

func (hostProbe) ReadFile(p string) ([]byte, error) { return os.ReadFile(p) }

func (hostProbe) Dial(p string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	c, err := (&net.Dialer{}).DialContext(ctx, "unix", p)
	if err != nil {
		return err
	}
	return c.Close()
}
