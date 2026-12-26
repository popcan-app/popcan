//go:build !linux

package carry

import (
	"context"
	"errors"
	"io"
)

func size(context.Context, string) (Size, error) { return Size{}, errors.ErrUnsupported }

func names(context.Context, string, ask, io.Writer) error { return errors.ErrUnsupported }

func unlink(context.Context, string) error { return errors.ErrUnsupported }

func flush(string) error { return errors.ErrUnsupported }

func each(context.Context, string, inFiles, bool, func(entry) error) (int64, error) {
	return 0, errors.ErrUnsupported
}
