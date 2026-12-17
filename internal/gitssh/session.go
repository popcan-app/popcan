package gitssh

import (
	"context"
	"io"
	"time"

	"golang.org/x/crypto/ssh"
)

// channel is an SSH channel that also stops reading when the connection is over.
type channel struct {
	ssh.Channel
	ctx context.Context
}

func (c channel) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.Channel.Read(p)
}

// session waits for the one command a client may send. Everything else a session can ask for is refused.
func (s *Server) session(ctx context.Context, ch ssh.Channel, reqs <-chan *ssh.Request, name string) {
	defer func() { _ = ch.Close() }()
	wait := time.NewTimer(s.o.Limits.Handshake)
	defer wait.Stop()
	for tries := 0; ; tries++ {
		select {
		case <-ctx.Done():
			return
		case <-wait.C:
			return
		case r, ok := <-reqs:
			if !ok || tries > 16 {
				return
			}
			switch r.Type {
			case "exec":
				_ = r.Reply(true, nil)
				go ssh.DiscardRequests(reqs)
				s.exec(ctx, ch, r.Payload, name)
				return
			case "shell":
				_ = r.Reply(true, nil)
				go ssh.DiscardRequests(reqs)
				_, _ = io.WriteString(ch.Stderr(), "The key works. There is no shell here: use git clone, fetch and push.\r\n")
				exit(ch, 1)
				return
			}
			_ = r.Reply(false, nil)
		}
	}
}

func exit(ch ssh.Channel, code uint32) {
	_ = ch.CloseWrite()
	_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{code}))
}

func (s *Server) exec(ctx context.Context, ch ssh.Channel, payload []byte, name string) {
	var cmd struct{ Line string }
	push, err := false, ssh.Unmarshal(payload, &cmd)
	if err == nil {
		push, err = parseCommand(cmd.Line)
	}
	if err != nil {
		_, _ = io.WriteString(ch.Stderr(), "Popcan: "+printable(err.Error())+"\r\n")
		exit(ch, 128)
		return
	}
	rw := channel{Channel: ch, ctx: ctx}
	if push {
		err = servePush(ctx, rw, s.o.Repo, "Git ("+name+")", s.o.Limits.Pack)
	} else {
		err = serveFetch(ctx, rw, s.o.Repo)
	}
	if err != nil {
		if ctx.Err() == nil {
			s.o.Log.Warn("git over ssh: a command failed", "push", push)
			_, _ = io.WriteString(ch.Stderr(), "Popcan: the command could not be finished.\r\n")
		}
		exit(ch, 1)
		return
	}
	exit(ch, 0)
}
