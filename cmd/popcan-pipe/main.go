// popcan-pipe joins a socket with ports of one server app, and ports of its own with a socket of Popcan, in the network of
// that app.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/popcan-app/popcan/internal/serverapps/pipe"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type way struct{ name, port string }

type ways []way

func (w *ways) String() string { return "" }

func (w *ways) Set(s string) error {
	name, port, _ := strings.Cut(s, "=")
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 || name == "" {
		return errors.New("a way is name=port")
	}
	*w = append(*w, way{name, port})
	return nil
}

func run(ctx context.Context, args []string) error {
	var in ways
	f := flag.NewFlagSet("popcan-pipe", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	to := f.String("to", "", "the socket of Popcan")
	f.Var(&in, "way", "name=port of what the app reaches there")
	if err := f.Parse(args); err != nil {
		return err
	}
	args = f.Args()
	if len(args) == 1 || len(args) == 0 && len(in) == 0 || (len(in) > 0) != (*to != "") {
		return errors.New("popcan-pipe needs a socket and at least one service:port, or -to a socket and at least one -way name=port")
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var works []func() error
	for _, w := range in {
		l, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", ":"+w.port)
		if err != nil {
			return err
		}
		works = append(works, func() error { return pipe.Lead(ctx, l, *to, w.name) })
	}
	if len(args) > 0 {
		l, err := pipe.Listen(ctx, args[0])
		if err != nil {
			return err
		}
		works = append(works, func() error { return pipe.Serve(ctx, l, args[1:]) })
	}
	ended := make(chan error, len(works))
	for _, work := range works {
		go func() { ended <- work() }()
	}
	var err error
	for range works {
		err = errors.Join(err, <-ended)
		stop()
	}
	return err
}
