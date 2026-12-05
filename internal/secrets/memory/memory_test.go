package memory_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/secrets/secretstest"
)

func TestConformance(t *testing.T) {
	secretstest.Run(t, func(*testing.T) secrets.Store { return memory.New() })
}
