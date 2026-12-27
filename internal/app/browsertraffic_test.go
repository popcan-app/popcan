package app

import (
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/traffic"
)

func TestTheBrowserIsTheSameForToolsAndTraffic(t *testing.T) {
	if agenttools.Browser != traffic.Browser {
		t.Fatal(agenttools.Browser, traffic.Browser)
	}
}
