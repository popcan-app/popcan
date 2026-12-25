package sftp

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

const largest = 64 << 10

// heard is how long restic needs to take the last line of a helper before it may end.
const heard = time.Second

// Helper is popcan sidecar sftp with its arguments.
func Helper(ctx context.Context, args []string, in io.Reader, out, said io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: popcan sidecar sftp FILE")
	}
	f, err := os.Open(args[0])
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, largest))
	if err != nil {
		return err
	}
	s, err := engine.ReadSFTP(b)
	if err != nil {
		return err
	}
	err = Carry(ctx, s, os.Getenv("HTTPS_PROXY"), in, out)
	if err == nil {
		return nil
	}
	line := engine.HostGone
	switch {
	case errors.Is(err, engine.ErrHostKey):
		line = engine.HostKeyChanged
	case errors.Is(err, engine.ErrRefused):
		line = engine.HostRefused
	}
	_, _ = io.WriteString(said, line+"\n")
	t := time.NewTimer(heard)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
	return err
}
