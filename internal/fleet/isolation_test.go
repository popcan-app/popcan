package fleet

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestIsolationOnConnectKeepsTheLANSubnets(t *testing.T) {
	for name, c := range map[string]struct {
		features []string
		want     []string
	}{
		"subnets":    {[]string{"isolationSubnets"}, []string{"192.168.1.0/24"}},
		"no subnets": {nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.p.SetInitial(func() deviceapitest.State {
				s := deviceapitest.Default()
				s.Features = append(s.Features, c.features...)
				s.ExtraSubnets = []string{"192.168.1.0/24"}
				return s
			})
			ctx := context.Background()
			d := e.create(t)
			if err := e.m.Start(ctx, d.ID); err != nil {
				t.Fatal(err)
			}
			if err := e.m.Do(ctx, d.ID, func(*deviceapi.Client) error { return nil }); err != nil {
				t.Fatal(err)
			}
			dev := e.p.Device(d.ID)
			deadline := time.Now().Add(5 * time.Second)
			for dev.State().Isolated == nil && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			st := dev.State()
			if st.Isolated == nil || !slices.Equal(st.ExtraSubnets, c.want) {
				t.Fatalf("isolated %v, subnets %v", st.Isolated, st.ExtraSubnets)
			}
		})
	}
}
