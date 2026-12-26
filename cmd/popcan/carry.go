package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"

	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/serverapps/pipe"
)

func runCarry(ctx context.Context, args []string, stdout, stderr io.Writer, log *slog.Logger) error {
	switch args[0] {
	case carry.Give, carry.Take:
		fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
		fs.SetOutput(stderr)
		socket := fs.String("socket", carry.Socket, "where it answers")
		most := fs.Duration("most", 0, "end after this time, 0 for never")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *most > 0 {
			var stop context.CancelFunc
			ctx, stop = context.WithTimeout(ctx, *most)
			defer stop()
		}
		self, err := os.Executable()
		if err != nil {
			return err
		}
		l, err := pipe.Listen(ctx, *socket)
		if err != nil {
			return err
		}
		e := &carry.End{Gives: args[0] == carry.Give, Dir: carry.Data, Deep: fs.Args(), Join: self + " sidecar carry join", Log: log}
		return e.Serve(ctx, l)
	case "join":
		return carry.Join(args[1:], os.Stdin, os.Stdout)
	case "compare":
		fs := flag.NewFlagSet("compare", flag.ContinueOnError)
		fs.SetOutput(stderr)
		contents := fs.Bool("contents", false, "compare what is in the files too")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 2 {
			break
		}
		r, err := carry.Compare(ctx, fs.Arg(0), fs.Arg(1), *contents)
		if err != nil {
			return err
		}
		if err := json.NewEncoder(stdout).Encode(r); err != nil {
			return err
		}
		if !r.Same() {
			return carry.ErrDiffers
		}
		return nil
	}
	return errors.New("usage: popcan sidecar carry give|take [-socket FILE] [-most TIME] [DATABASE FOLDER...], or compare [-contents] DIR DIR")
}
