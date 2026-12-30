package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/popcan-app/popcan/internal/release"
	"github.com/popcan-app/popcan/internal/release/signed"
	"github.com/popcan-app/popcan/internal/serverapps"
)

const (
	// exitRefused tells popcan-image of host/ a wrong signature from a registry that does not answer.
	exitRefused = 3
	findLimit   = 2 * time.Minute
)

func runRelease(ctx context.Context, args []string, stdout io.Writer) error {
	switch {
	case len(args) == 0:
		b, err := json.MarshalIndent(struct {
			Version string `json:"version"`
			release.ReleaseTested
		}{release.Version, release.Tested}, "", "  ")
		if err != nil {
			return err
		}
		_, err = stdout.Write(append(b, '\n'))
		return err
	case len(args) == 2 && args[0] == "find":
		ctx, cancel := context.WithTimeout(ctx, findLimit)
		defer cancel()
		found, err := signed.New(serverapps.NewRegistry(), release.Version).Find(ctx, args[1])
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, found)
		return err
	}
	return errors.New("usage: popcan release [find IMAGE]")
}
