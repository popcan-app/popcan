package podman

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
)

// endsWithin is how long the engine may take to see the end of a program whose streams are closed.
const endsWithin = 10 * time.Second

func (r *Runtime) Do(ctx context.Context, app string, placement int64, c run.Command) (run.Result, error) {
	if c.Check() != nil {
		return run.Result{}, run.ErrInvalid
	}
	a := r.live(app)
	late := time.NewTimer(r.patience)
	defer late.Stop()
	select {
	case a.doing <- struct{}{}:
	case <-ctx.Done():
		return run.Result{}, ctx.Err()
	case <-late.C:
		return run.Result{}, run.ErrLate
	}
	name, err := r.doesIn(ctx, app, placement, c.Service)
	if err != nil {
		<-a.doing
		return run.Result{}, err
	}
	type end struct {
		run.Result
		err error
	}
	ended := make(chan end, 1)
	go func() {
		defer func() { <-a.doing }()
		out, err := r.does(context.WithoutCancel(ctx), name, c)
		ended <- end{out, err}
	}()
	select {
	case e := <-ended:
		return e.Result, e.err
	case <-ctx.Done():
		return run.Result{}, ctx.Err()
	case <-late.C:
		r.log.Warn("a program in a server app takes too long", "app", app, "service", c.Service)
		return run.Result{}, run.ErrLate
	}
}

func (r *Runtime) doesIn(ctx context.Context, app string, placement int64, service string) (string, error) {
	x, err := r.find(app, placement)
	if err != nil {
		return "", err
	}
	_, _, name, err := r.serving(ctx, x, app, service)
	return name, err
}

// does runs a program to its end, however long that takes.
func (r *Runtime) does(ctx context.Context, name string, c run.Command) (run.Result, error) {
	none := run.Result{}
	var x struct {
		ID string `json:"Id"`
	}
	err := r.e.Do(ctx, http.MethodPost, "/containers/"+url.PathEscape(name)+"/exec", nil, map[string]any{
		"AttachStdin": true, "AttachStdout": true, "AttachStderr": true, "User": c.User, "Cmd": c.Args,
	}, &x)
	if err != nil {
		return none, r.mapErr("exec", err)
	}
	rw, err := r.e.Duplex(ctx, "/exec/"+x.ID+"/start", nil, map[string]any{"Detach": false, "Tty": false})
	if err != nil {
		return none, r.mapErr("exec", err)
	}
	defer rw.Close()
	half, ok := rw.(interface{ CloseWrite() error })
	if !ok {
		return none, run.ErrUnavailable
	}
	go func() {
		// A program that ends before it read everything is none that failed.
		_, _ = io.WriteString(rw, c.Input)
		_ = half.CloseWrite()
	}()
	out := &most{}
	if err := apart(out, out, rw); err != nil {
		return none, run.ErrUnavailable
	}
	code, err := r.exitOf(ctx, x.ID)
	if err != nil {
		return none, err
	}
	text := strings.ToValidUTF8(string(out.b), "")
	return run.Result{Exit: code, Out: text, More: out.more}, nil
}

func (r *Runtime) exitOf(ctx context.Context, id string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, endsWithin)
	defer cancel()
	for {
		var end struct {
			Running  bool
			ExitCode int
		}
		err := r.e.Do(ctx, http.MethodGet, "/exec/"+id+"/json", nil, nil, &end)
		switch {
		case err != nil && ctx.Err() == nil:
			if err = r.mapErr("exec", err); errors.Is(err, run.ErrNotFound) {
				// The container went, and the program with it.
				err = run.ErrState
			}
			return 0, err
		case err == nil && !end.Running:
			return end.ExitCode, nil
		}
		select {
		case <-ctx.Done():
			return 0, run.ErrUnavailable
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// most keeps the beginning and takes the rest, so that the program never waits for a reader.
type most struct {
	b    []byte
	more bool
}

func (m *most) Write(b []byte) (int, error) {
	n := min(len(b), run.MaxCommandOut-len(m.b))
	m.b = append(m.b, b[:n]...)
	m.more = m.more || n < len(b)
	return len(b), nil
}
