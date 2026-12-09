package scripthosttest_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/scripthosttest"
)

func TestHost(t *testing.T) {
	scripthosttest.Run(t, func(*testing.T) scripthost.Engine { return scripthost.New(nil, nil) })
}
