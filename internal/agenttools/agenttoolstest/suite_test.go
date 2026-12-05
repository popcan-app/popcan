package agenttoolstest_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/agenttoolstest"
)

func TestUnwiredSkips(t *testing.T) {
	d := agenttools.DevicesOr(nil)
	if _, err := d.List(t.Context()); err == nil {
		t.Fatal("unwired devices listed")
	}
	_ = agenttoolstest.Run
}
