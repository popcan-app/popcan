package handover

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	// partFile is the one file on its way. No name that goes begins with this one.
	partFile   = ".part"
	mostFiles  = 2_000_000
	fetchTries = 6
	fetchPause = 2 * time.Second
	listWait   = 10 * time.Minute
)

var errDiffers = fmt.Errorf("%w: a file changed on its way", devices.ErrUnavailable)

// fetcher brings the data of the main machine into a folder.
type fetcher struct {
	client *http.Client
	root   *os.Root
	dir    string
	job    string
	last   bool
	pause  time.Duration
	said   func(devices.Fetched)

	at devices.Fetched
}

func (s *Successor) fetcher(dial helper.Dial, a wire.MainFetches, said func(devices.Fetched)) (*fetcher, error) {
	dir := filepath.Join(s.Data, Coming)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	pause := s.pause
	if pause == 0 {
		pause = fetchPause
	}
	return &fetcher{
		client: &http.Client{Transport: &http.Transport{DisableCompression: true, MaxResponseHeaderBytes: 16 << 10, IdleConnTimeout: time.Minute, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dial(ctx, netip.AddrPortFrom(wire.Main, wire.PortMain).String())
		}}},
		root: root, dir: dir, job: a.Job, last: a.Last, pause: pause, said: said,
	}, nil
}

func (f *fetcher) close() {
	f.client.CloseIdleConnections()
	_ = f.root.Close()
}

func (f *fetcher) get(ctx context.Context, path string, q url.Values) (*http.Response, error) {
	q.Set("job", f.job)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://main"+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	res, err := f.client.Do(req)
	if err != nil {
		return nil, devices.ErrUnavailable
	}
	if res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		if res.StatusCode == http.StatusNotFound {
			return nil, devices.ErrNotFound
		}
		return nil, devices.ErrUnavailable
	}
	return res, nil
}

// again repeats what a cut line ended.
func (f *fetcher) again(ctx context.Context, do func() error) error {
	for n := 1; ; n++ {
		err := do()
		if err == nil || !errors.Is(err, devices.ErrUnavailable) || n == fetchTries || ctx.Err() != nil {
			return errors.Join(ctx.Err(), err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(f.pause):
		}
	}
}

func (f *fetcher) list(ctx context.Context) ([]wire.MainFile, error) {
	var out []wire.MainFile
	for after, more := "", true; more; {
		err := f.again(ctx, func() error {
			ctx, stop := context.WithTimeout(ctx, listWait)
			defer stop()
			res, err := f.get(ctx, wire.MainListPath, url.Values{"after": {after}})
			if err != nil {
				return err
			}
			defer func() { _ = res.Body.Close() }()
			var l wire.MainList
			if err := wire.Decode(res.Body, wire.MaxAnswer, &l); err != nil {
				return errors.Join(devices.ErrUnavailable, err)
			}
			for _, x := range l.Files {
				if x.Name <= after || !goes(topOf(x.Name)) || f.last && !x.Folder && x.Sum == "" {
					return wire.ErrMessage
				}
				after = x.Name
			}
			out, more = append(out, l.Files...), l.More
			return nil
		})
		if err != nil {
			return nil, err
		}
		if len(out) > mostFiles {
			return nil, devices.ErrLimit
		}
	}
	return out, nil
}

// all makes the folder the same as the list, and answers how much came now.
func (f *fetcher) all(ctx context.Context, list []wire.MainFile) (int64, error) {
	if err := f.clear(list); err != nil {
		return 0, err
	}
	f.at.Total = size(list)
	brought := int64(0)
	for _, x := range list {
		if err := ctx.Err(); err != nil {
			return brought, err
		}
		if x.Folder {
			if err := f.root.MkdirAll(filepath.FromSlash(x.Name), 0o700); err != nil {
				return brought, full(err)
			}
			continue
		}
		have, err := f.have(ctx, x)
		if err != nil {
			return brought, err
		}
		if !have {
			err := f.again(ctx, func() error { return f.bring(ctx, x) })
			if errors.Is(err, devices.ErrNotFound) && !f.last {
				err = nil
			}
			if err != nil {
				return brought, full(err)
			}
			brought += x.Size
		}
		f.at.Bytes += x.Size
		f.said(f.at)
	}
	if !f.last {
		return brought, nil
	}
	return brought, f.settle(list)
}

func full(err error) error {
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
		return fmt.Errorf("%w: %w", devices.ErrDiskFull, err)
	}
	return err
}

// have says that the file is here already. The first times its size is enough, since what is wrong shows the last time.
func (f *fetcher) have(ctx context.Context, x wire.MainFile) (bool, error) {
	at := filepath.FromSlash(x.Name)
	i, err := f.root.Lstat(at)
	if errors.Is(err, fs.ErrNotExist) || err == nil && i.Size() != x.Size {
		return false, nil
	}
	if err != nil || !f.last {
		return err == nil, err
	}
	sum, err := sumFile(ctx, filepath.Join(f.dir, at))
	if err != nil || sum != x.Sum {
		return false, err
	}
	// What an earlier pass brought may be in the memory alone.
	h, err := f.root.OpenFile(at, os.O_RDWR, 0)
	if err != nil {
		return false, err
	}
	return true, errors.Join(f.dated(x), flush(h), h.Close())
}

func (f *fetcher) bring(ctx context.Context, x wire.MainFile) error {
	to, err := f.root.OpenFile(partFile, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = to.Close() }()
	got := int64(0)
	err = f.again(ctx, func() error {
		res, err := f.get(ctx, wire.MainFilePath, url.Values{"name": {x.Name}, "from": {strconv.FormatInt(got, 10)}})
		if err != nil {
			return err
		}
		defer func() { _ = res.Body.Close() }()
		want := int64(-1)
		if res.ContentLength >= 0 {
			want = got + res.ContentLength
		}
		for {
			n, err := io.CopyN(to, res.Body, 4<<20)
			got += n
			f.said(devices.Fetched{Bytes: f.at.Bytes + min(got, x.Size), Total: f.at.Total})
			if errors.Is(err, io.EOF) && got == want {
				return nil
			}
			if werr, ok := errors.AsType[*fs.PathError](err); ok {
				return werr
			}
			if err != nil {
				return devices.ErrUnavailable
			}
		}
	})
	if err != nil {
		return err
	}
	if f.last {
		sum, err := sumFile(ctx, filepath.Join(f.dir, partFile))
		if err != nil {
			return err
		}
		if sum != x.Sum {
			return errDiffers
		}
		if err := flush(to); err != nil {
			return err
		}
	}
	at := filepath.FromSlash(x.Name)
	return errors.Join(to.Close(), f.root.MkdirAll(filepath.Dir(at), 0o700), f.root.Rename(partFile, at), f.dated(x))
}

// dated gives a file the time it had: files of skills show it, and old ones are cleaned by it.
func (f *fetcher) dated(x wire.MainFile) error {
	at := time.Unix(0, x.Changed)
	return f.root.Chtimes(filepath.FromSlash(x.Name), at, at)
}

// clear removes what is not on the list, or is a folder there and a file here.
func (f *fetcher) clear(list []wire.MainFile) error {
	var gone []string
	err := fs.WalkDir(f.root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		i, ok := slices.BinarySearchFunc(list, name, func(x wire.MainFile, name string) int { return strings.Compare(x.Name, name) })
		if ok && list[i].Folder == d.IsDir() && (d.IsDir() || d.Type().IsRegular()) {
			return nil
		}
		gone = append(gone, name)
		if d.IsDir() {
			return fs.SkipDir
		}
		return nil
	})
	for _, name := range gone {
		err = errors.Join(err, f.root.RemoveAll(filepath.FromSlash(name)))
	}
	return err
}

func (f *fetcher) settle(list []wire.MainFile) error {
	dirs := map[string]bool{".": true}
	for _, x := range list {
		if x.Folder {
			dirs[x.Name] = true
		} else {
			dirs[path.Dir(x.Name)] = true
		}
	}
	for d := range dirs {
		if err := settle(filepath.Join(f.dir, filepath.FromSlash(d))); err != nil {
			return err
		}
	}
	return settle(filepath.Dir(f.dir))
}
