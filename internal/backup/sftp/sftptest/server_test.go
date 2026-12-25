package sftptest

import (
	"io"
	"testing"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

func TestTheAnswerIsAPlace(t *testing.T) {
	t.Parallel()
	for _, s := range []engine.SFTP{Serve(t, "127.0.0.1", func(io.ReadWriter) {}), ServeKey(t, "127.0.0.1", func(io.ReadWriter) {})} {
		if _, err := s.File("sftp"); err != nil {
			t.Fatal(err)
		}
	}
}
