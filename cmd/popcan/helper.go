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

func runShelf(ctx context.Context, args []string, stdout io.Writer) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	deleted := len(args) == 3 && args[1] == "--deleted"
	switch {
	case len(args) == 1 && args[0] == "allow":
		if err := app.AllowShelf(cfg); err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, "for a day, the main machine may give its place to this one")
		return err
	case len(args) > 0 && args[0] == "export" && (len(args) == 2 && args[1] != "--deleted" || deleted):
		n, err := app.ExportShelf(ctx, cfg, args[len(args)-1], deleted)
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.New("no backups lie on this machine")
		}
		_, err = fmt.Fprintf(stdout, "%d files are in %s; a new server finds the backups there as on another disk\n", n, args[len(args)-1])
		return err
	}
	return errors.New("usage: popcan shelf [export [--deleted] FOLDER | allow]")
}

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
