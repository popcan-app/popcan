package scripthosttest_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/scripthost/scripthosttest"
)

func TestRun(t *testing.T) {
	scripthosttest.Run(t, func(t *testing.T) scripthost.Engine { return runnertest.New(t) })
}
