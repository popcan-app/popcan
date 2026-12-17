package appupdates

import (
	"context"
	"io"
	"time"
)

// fileWait is how long one app file may take. An index keeps the shorter fetchWait.
const fileWait = 45 * time.Minute

type fileBody struct {
	io.Reader
	io.Closer
	stop context.CancelFunc
}

func (b fileBody) Close() error {
	defer b.stop()
	return b.Closer.Close()
}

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
	target := u + v.File
	if _, host, gh := parseGitHubRepo(u); gh && validDownloadURL(v.File, host) {
		target = v.File
	} else if !validFile(v.File) {
		return nil, ErrInvalid
	}
	ctx, stop := context.WithTimeout(ctx, fileWait)
	body, n, err := fetchURL(ctx, s.files, target, v.Size)
	if err != nil {
		stop()
		return nil, err
	}
	if n >= 0 && n != v.Size {
		_ = body.Close()
		stop()
		return nil, ErrFetch
	}
	return fileBody{io.LimitReader(body, v.Size), body, stop}, nil
}
