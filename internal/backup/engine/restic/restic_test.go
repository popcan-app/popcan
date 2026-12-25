package restic

import (
	"testing"

	"github.com/popcan-app/popcan/internal/backup/enginetest"
)

func trial(t *testing.T) (enginetest.Local, enginetest.Fixture) {
	t.Helper()
	l := enginetest.Local{Program: enginetest.Program(t, Version), Cache: t.TempDir(), Volumes: map[string]string{}}
	return l, enginetest.Folders(t, New(l))
}

func TestResticIsAnEngine(t *testing.T) {
	t.Parallel()
	enginetest.Program(t, Version)
	enginetest.Run(t, func(t *testing.T) enginetest.Fixture {
		_, f := trial(t)
		return f
	})
}
