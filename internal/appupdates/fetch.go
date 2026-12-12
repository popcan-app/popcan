package appupdates

import (
	"context"
	"io"
)

func (s *Service) Index(ctx context.Context, base string, wanted map[string]bool) (map[string][]Version, error) {
	u, ok := CleanURL(base)
	if !ok {
		return nil, ErrInvalid
	}
	return s.fetchIndex(ctx, u, wanted)
}

func (s *Service) Fetch(ctx context.Context, base string, v Version) (io.ReadCloser, error) {
	u, ok := CleanURL(base)
	if !ok || !validFile(v.File) || v.Size <= 0 || v.Size > MaxAPKBytes {
		return nil, ErrInvalid
	}
	body, n, err := s.get(ctx, u, v.File, v.Size)
	if err != nil {
		return nil, err
	}
	if n >= 0 && n != v.Size {
		_ = body.Close()
		return nil, ErrFetch
	}
	return struct {
		io.Reader
		io.Closer
	}{io.LimitReader(body, v.Size), body}, nil
}
