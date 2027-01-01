// Package appmsg takes the messages of apps on the server, in the forms of Gotify and of Apprise.
package appmsg

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path"
	"time"

	"github.com/popcan-app/popcan/internal/appin"
	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	MaxBody = 64 << 10

	requestTime = 30 * time.Second
	// keepTime leaves an app that waits 6 seconds its answer.
	keepTime = 5 * time.Second
)

type appKey struct{}

// Server answers what apps send to spec.MessagesPort. Its line says which app that is.
type Server struct {
	*appin.Line
	to     appposts.Taker
	log    *slog.Logger
	server *http.Server
}

func New(to appposts.Taker, log *slog.Logger) *Server {
	s := &Server{Line: appin.NewLine(spec.WayMessages), to: to, log: log}
	s.server = &http.Server{
		Handler: http.HandlerFunc(s.serve),
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, appKey{}, appin.App(c))
		},
		ReadTimeout:    requestTime,
		WriteTimeout:   requestTime,
		IdleTimeout:    2 * requestTime,
		MaxHeaderBytes: 16 << 10,
		ErrorLog:       slog.NewLogLogger(log.Handler(), slog.LevelDebug),
	}
	go func() { _ = s.server.Serve(s.Line) }()
	return s
}

func (s *Server) Close() error { return errors.Join(s.server.Close(), s.Line.Close()) }

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	form, ok := forms[path.Clean("/"+r.URL.Path)]
	switch {
	case !ok:
		http.Error(w, "Popcan takes messages at /message and /notify", http.StatusNotFound)
		return
	case r.Method != http.MethodPost:
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "Popcan only takes messages here", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBody))
	if large := (*http.MaxBytesError)(nil); errors.As(err, &large) {
		http.Error(w, "the message is too long", http.StatusRequestEntityTooLarge)
		return
	} else if err != nil {
		http.Error(w, "the message did not come whole", http.StatusBadRequest)
		return
	}
	app, _ := r.Context().Value(appKey{}).(string)
	p, err := read(form, app, r.Header.Get("Content-Type"), body)
	switch {
	case errors.Is(err, errForm):
		http.Error(w, "a message is JSON or a form", http.StatusUnsupportedMediaType)
		return
	case err != nil:
		http.Error(w, "this is no message with a title or a text", http.StatusBadRequest)
		return
	}
	// An app that hangs up as soon as all is sent has sent it all the same.
	ctx, stop := context.WithTimeout(context.WithoutCancel(r.Context()), keepTime)
	defer stop()
	if err := s.to.Take(ctx, p); err != nil {
		s.log.Warn("a message of a server app was not kept", "app", app, "err", err)
		http.Error(w, "not kept, try again later", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"id":1}`)
}
