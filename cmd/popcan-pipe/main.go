// popcan-pipe joins a socket with ports of one server app, in the network of that app.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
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

func run(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errors.New("popcan-pipe needs a socket and at least one service:port")
	}
	l, err := pipe.Listen(ctx, args[0])
	if err != nil {
		return err
	}
	return pipe.Serve(ctx, l, args[1:])
}
