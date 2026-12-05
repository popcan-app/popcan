package devicestest_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/devicestest"
	"github.com/popcan-app/popcan/internal/devices/fake"
)

func TestSuiteRunsAgainstTheFake(t *testing.T) {
	devicestest.Run(t, func(t *testing.T) devices.Provider {
		p := fake.New(nil)
		t.Cleanup(func() { _ = p.Close() })
		return p
	})
}
