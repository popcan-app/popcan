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
)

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
		return app.RunHelper(ctx, cfg, log)
	case len(args) >= 3 && args[0] == "join" && (len(args) == 3 || len(args) == 4 && args[3] == "--delete-phone"):
		name, err := app.JoinAsHelper(ctx, cfg, args[1], args[2], len(args) == 4)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "this machine belongs to the Popcan at %s now, as %q\n", args[1], name)
		return err
	case len(args) == 2 && args[0] == "address":
		if err := app.HelperAddress(cfg, args[1]); err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "this machine looks for its Popcan at %s now\n", args[1])
		return err
	}
	return errors.New("usage: popcan helper [join ADDRESS CODE [--delete-phone] | address ADDRESS]")
}
