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
	if !ok || v.Size <= 0 || v.Size > MaxAPKBytes {
		return nil, ErrInvalid
	}
	var body io.ReadCloser
	var n int64
	var err error
	if _, host, gh := parseGitHubRepo(u); gh && validDownloadURL(v.File, host) {
		body, n, err = s.getURL(ctx, v.File, v.Size)
	} else {
		if !validFile(v.File) {
			return nil, ErrInvalid
		}
		body, n, err = s.get(ctx, u, v.File, v.Size)
	}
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
