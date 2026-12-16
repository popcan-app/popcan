package runner

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"time"
)

const localGrace = 5 * time.Second

// Local runs the supervisor as a child process with an empty environment. Nothing contains the
// scripts it runs, so it is for tests and for sources that ship with Popcan.
type Local struct{ Command []string }

type localConn struct {
	io.Reader
	io.WriteCloser
	cmd *exec.Cmd
}

func (l Local) Dial(context.Context) (io.ReadWriteCloser, error) {
	if len(l.Command) == 0 {
		return nil, errors.New("no supervisor command")
	}
	cmd := exec.Command(l.Command[0], l.Command[1:]...) //nolint:noctx // the process ends with its connection
	cmd.Dir, cmd.Env = "/", []string{}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, errors.New("the supervisor has no input")
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, errors.New("the supervisor has no output")
	}
	if err := cmd.Start(); err != nil {
		return nil, errors.New("the supervisor did not start")
	}
	return &localConn{Reader: out, WriteCloser: in, cmd: cmd}, nil
}

func (c *localConn) Close() error {
	_ = c.WriteCloser.Close()
	late := time.AfterFunc(localGrace, func() { _ = c.cmd.Process.Kill() })
	defer late.Stop()
	return c.cmd.Wait()
}
