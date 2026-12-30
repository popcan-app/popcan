package local

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/popcan-app/popcan/internal/dialguard"
)

const (
	quietFor     = 45 * time.Second
	maxRedirects = 5
)

var (
	errChanged = errors.New("speech: the file is not the one of the list")
	errGone    = errors.New("speech: the address does not have the file")
	errPrivate = errors.New("speech: the address is not on the internet")
)

// NewClient reaches the internet alone, over https, and goes through no proxy.
func NewClient() *http.Client {
	d := &net.Dialer{Timeout: 15 * time.Second, Control: dialguard.Public.Control(errPrivate)}
	return &http.Client{
		Transport: &http.Transport{DialContext: d.DialContext, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 15 * time.Second, ResponseHeaderTimeout: 30 * time.Second, IdleConnTimeout: 30 * time.Second, MaxIdleConnsPerHost: 2, DisableCompression: true},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if r.URL.Scheme != "https" || len(via) > maxRedirects {
				return errPrivate
			}
			return nil
		},
	}
}

type fetcher struct {
	client *http.Client
	d      folders
}

func full(err error) bool { return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) }

// file brings f to the disk, from the first of its addresses that has it, and goes on where an earlier try was cut. said gets
// how much of it is here. errChanged means that every address that answered has another file.
func (x fetcher) file(ctx context.Context, f file, said func(int64)) error {
	if x.d.has(f) {
		return nil
	}
	size, sum := f.arrives()
	part := x.d.at(dirParts, sum)
	var last error
	for _, address := range f.URLs {
		err := x.part(ctx, address, part, size, sum, said)
		if errors.Is(err, errChanged) {
			// What came from another address before may be what is wrong.
			err = x.part(ctx, address, part, size, sum, said)
		}
		if err == nil {
			err = x.place(f, part)
		}
		switch {
		case err == nil:
			return nil
		case ctx.Err() != nil:
			return ctx.Err()
		case full(err):
			return ErrFull
		case last == nil || errors.Is(last, errChanged) || errors.Is(last, errGone):
			last = err
		}
	}
	return last
}

func (x fetcher) part(ctx context.Context, address, path string, size int64, sum string, said func(int64)) error {
	h := sha256.New()
	w, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer func() { _ = w.Close() }()
	have, err := io.Copy(h, w)
	if err != nil {
		return err
	}
	if have > size {
		have = 0
		h.Reset()
	}
	if have < size {
		if have, err = x.get(ctx, address, w, h, have, size, said); err != nil {
			return err
		}
	}
	if have != size {
		return io.ErrUnexpectedEOF
	}
	if hex.EncodeToString(h.Sum(nil)) != sum {
		return errors.Join(errChanged, os.Remove(path))
	}
	return w.Sync()
}

type hasher interface {
	io.Writer
	Reset()
}

func (x fetcher) get(ctx context.Context, address string, w *os.File, h hasher, have, size int64, said func(int64)) (int64, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	quiet := time.AfterFunc(quietFor, cancel)
	defer quiet.Stop()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return have, err
	}
	r.Header.Set("User-Agent", "Popcan")
	r.Header.Set("Accept-Encoding", "identity")
	if have > 0 {
		r.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	res, err := x.client.Do(r)
	if err != nil {
		return have, err
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusPartialContent && have > 0 && strings.HasPrefix(res.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", have)):
	case res.StatusCode == http.StatusOK:
		have = 0
		h.Reset()
	case res.StatusCode >= 400 && res.StatusCode < 500 && res.StatusCode != http.StatusRequestTimeout && res.StatusCode != http.StatusTooManyRequests:
		return have, fmt.Errorf("%w: %d", errGone, res.StatusCode)
	default:
		return have, fmt.Errorf("speech: the address answered %d", res.StatusCode)
	}
	if err := w.Truncate(have); err != nil {
		return have, err
	}
	if _, err := w.Seek(have, io.SeekStart); err != nil {
		return have, err
	}
	said(have)
	buf := make([]byte, 256<<10)
	for {
		n, err := res.Body.Read(buf)
		if n > 0 {
			quiet.Reset(quietFor)
			if have+int64(n) > size {
				return have, errors.Join(errChanged, w.Truncate(0))
			}
			if _, err := w.Write(buf[:n]); err != nil {
				return have, err
			}
			_, _ = h.Write(buf[:n])
			have += int64(n)
			said(have)
		}
		if err == io.EOF {
			return have, nil
		}
		if err != nil {
			return have, err
		}
	}
}

// place unpacks what arrived, compares it and gives it its name.
func (x fetcher) place(f file, part string) error {
	to := x.d.at(dirFiles, f.SHA256)
	if f.Packed == nil {
		return os.Rename(part, to)
	}
	in, err := os.Open(part)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	open := part + ".open"
	out, err := os.OpenFile(open, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close(); _ = os.Remove(open) }()
	z, err := gzip.NewReader(bufio.NewReaderSize(in, 256<<10))
	if err != nil {
		return errors.Join(errChanged, os.Remove(part))
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(z, f.Bytes+1))
	if err != nil && full(err) {
		return err
	}
	if err != nil || n != f.Bytes || hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
		return errors.Join(errChanged, os.Remove(part))
	}
	if err := errors.Join(out.Sync(), os.Rename(open, to)); err != nil {
		return err
	}
	return os.Remove(part)
}

// small gets a file that is kept in memory for an answer, such as a sample, and keeps it on the disk.
func (x fetcher) small(ctx context.Context, address string, size int64, sum string) ([]byte, error) {
	at := x.d.at(dirSmall, sum)
	same := func(b []byte) bool {
		s := sha256.Sum256(b)
		return int64(len(b)) == size && hex.EncodeToString(s[:]) == sum
	}
	if b, err := os.ReadFile(at); err == nil && same(b) {
		return b, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, ErrSource
	}
	r.Header.Set("User-Agent", "Popcan")
	res, err := x.client.Do(r)
	if err != nil {
		return nil, ErrSource
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(res.Body, size+1))
	if err != nil || res.StatusCode != http.StatusOK || !same(b) {
		return nil, ErrSource
	}
	part := at + ".part"
	if os.WriteFile(part, b, 0o644) == nil {
		_ = os.Rename(part, at)
	}
	return b, nil
}
