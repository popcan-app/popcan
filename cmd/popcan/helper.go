package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/popcan-app/popcan/internal/app"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/machines/helper"
)

var errTunnel = errors.New("this build has no tunnel between machines")

func openTunnel(context.Context, helper.Line) (helper.Tunnel, error) { return nil, errTunnel }

func runHelper(ctx context.Context, args []string, stdout io.Writer, log *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	if err := app.EnsureDataDir(cfg); err != nil {
		return err
	}
	switch {
	case len(args) == 0:
		return app.RunHelper(ctx, cfg, openTunnel, log)
	case len(args) == 3 && args[0] == "join":
		name, err := app.JoinAsHelper(ctx, cfg, openTunnel, args[1], args[2])
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "this machine belongs to the Popcan at %s now, as %q\n", args[1], name)
		return err
	}
	return errors.New("usage: popcan helper [join ADDRESS CODE]")
}
