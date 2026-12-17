package fake_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/agentclitest"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
)

func TestConformance(t *testing.T) {
	device := fake.New()
	device.Device, device.Caps.Files = true, false
	for _, a := range []fake.Adapter{fake.New(), device} {
		conform(t, a)
	}
}

func conform(t *testing.T, a fake.Adapter) {
	t.Helper()
	agentclitest.Run(t, a, []agentclitest.Output{
		{Name: "done", Lines: []string{`{"type":"session","id":"s1"}`, `{"type":"usage","in":1,"out":2}`, `{"type":"text","text":"hi"}`, `{"type":"done"}`}, Ends: agentcli.Done{}},
		{Name: "limited", Lines: []string{`{"type":"limited","reset":1800000000}`}, Ends: agentcli.Limited{}},
		{Name: "signed out", Lines: []string{`{"type":"signed-out","text":"SECRET"}`}, Ends: agentcli.SignedOut{}, Hidden: "SECRET"},
	})
}
