package call

import (
	"context"
	"errors"
	"io"
	"strconv"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

// Piece is how much of an upload is held in memory. Every cloud takes a multiple of 5 MiB as a piece: Google wants one of
// 256 KiB, OneDrive of 320 KiB.
const Piece = 10 << 20

var buffers = sync.Pool{New: func() any { b := make([]byte, Piece); return &b }}

// Upload is one that a cloud takes in pieces.
type Upload struct {
	Size int64
	// Send answers up to where the cloud has the upload now, Size when it is an object. Its Caller has Once set.
	Send func(ctx context.Context, at int64, piece []byte) (int64, error)
	// Has asks the cloud for the same after a cut, since a piece may have come although the answer did not.
	Has  func(ctx context.Context) (int64, error)
	Wait func(ctx context.Context, d time.Duration) error
}

// Go sends all of from. Nothing becomes an object before its last byte could be read.
func (u Upload) Go(ctx context.Context, from io.Reader) error {
	b := buffers.Get().(*[]byte) //nolint:forcetypeassert // the pool makes nothing else
	defer buffers.Put(b)
	for at := int64(0); at < u.Size; {
		piece := (*b)[:min(u.Size-at, Piece)]
		if _, err := io.ReadFull(from, piece); err != nil {
			return err
		}
		if err := u.piece(ctx, at, piece); err != nil {
			return err
		}
		at += int64(len(piece))
	}
	return nil
}

func (u Upload) piece(ctx context.Context, begin int64, piece []byte) error {
	at, end, wait := begin, begin+int64(len(piece)), u.Wait
	if wait == nil {
		wait = sleep
	}
	for try := range tries + 1 {
		has, err := u.Send(ctx, at, piece[at-begin:])
		if errors.Is(err, engine.ErrPlaceGone) && ctx.Err() == nil && try < tries {
			if err := wait(ctx, time.Second<<try); err != nil {
				return err
			}
			has, err = u.Has(ctx)
		}
		switch {
		case err != nil:
			return err
		case has >= end:
			return nil
		case has < begin:
			return engine.ErrPlaceGone
		}
		at = has
	}
	return engine.ErrPlaceGone
}

// All reads a small object at once.
func All(from io.Reader, size int64) ([]byte, error) {
	b := make([]byte, size)
	_, err := io.ReadFull(from, b)
	return b, err
}

// Part leaves out the first bytes of an answer that has all of an object although a part was asked for.
func Part(body io.ReadCloser, whole bool, offset, length int64) (io.ReadCloser, error) {
	if whole && offset > 0 {
		if _, err := io.CopyN(io.Discard, body, offset); err != nil {
			_ = body.Close()
			return nil, err
		}
	}
	if whole && length > 0 {
		return struct {
			io.Reader
			io.Closer
		}{io.LimitReader(body, length), body}, nil
	}
	return body, nil
}

// Range is the header for a part; a length of 0 is all that follows.
func Range(offset, length int64) string {
	switch {
	case offset == 0 && length == 0:
		return ""
	case length == 0:
		return "bytes=" + itoa(offset) + "-"
	}
	return "bytes=" + itoa(offset) + "-" + itoa(offset+length-1)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// Content is the header of a piece of an upload.
func Content(at, length, size int64) string {
	return "bytes " + itoa(at) + "-" + itoa(at+length-1) + "/" + itoa(size)
}
