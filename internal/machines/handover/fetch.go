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
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	// partFile begins the names of the files on their way.
	partFile   = ".part-"
	pieceSize  = 8 << 20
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

	mu sync.Mutex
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
		client: &http.Client{Transport: &http.Transport{DisableCompression: true, MaxResponseHeaderBytes: 16 << 10, MaxIdleConnsPerHost: link.CopyStreams, IdleConnTimeout: time.Minute, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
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
	var need []wire.MainFile
	for _, x := range list {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if x.Folder {
			if err := f.root.MkdirAll(filepath.FromSlash(x.Name), 0o700); err != nil {
				return 0, full(err)
			}
			continue
		}
		have, err := f.have(ctx, x)
		if err != nil {
			return 0, err
		}
		if have {
			f.came(x.Size)
		} else {
			need = append(need, x)
		}
	}
	brought, err := f.bring(ctx, need)
	if err != nil || !f.last {
		return brought, err
	}
	return brought, f.settle(list)
}

func (f *fetcher) came(n int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.at.Bytes = min(f.at.Bytes+n, f.at.Total)
	f.said(f.at)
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

// incoming is a file on its way, which several connections may bring together.
type incoming struct {
	wire.MainFile
	part string
	to   *os.File
	left atomic.Int64
	gone atomic.Bool
}

type piece struct {
	*incoming
	from, size int64
}

// bring gets the files over several connections, since one is slow over a long line, and answers how much came.
func (f *fetcher) bring(ctx context.Context, need []wire.MainFile) (int64, error) {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	work := make(chan piece)
	var brought atomic.Int64
	var wg sync.WaitGroup
	for range link.CopyStreams {
		wg.Go(func() {
			for p := range work {
				if err := f.piece(ctx, p); err != nil {
					stop(full(err))
				}
				if p.left.Add(-1) > 0 {
					continue
				}
				if err := f.whole(ctx, p.incoming); err != nil {
					stop(full(err))
				} else if !p.gone.Load() {
					brought.Add(p.Size)
				}
			}
		})
	}
	for i, x := range need {
		if ctx.Err() != nil {
			break
		}
		in := &incoming{MainFile: x, part: partFile + strconv.Itoa(i)}
		var err error
		if in.to, err = f.root.OpenFile(in.part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600); err != nil {
			stop(full(err))
			break
		}
		in.left.Store(max((x.Size+pieceSize-1)/pieceSize, 1))
		for from := int64(0); from == 0 || from < x.Size; from += pieceSize {
			work <- piece{in, from, min(pieceSize, x.Size-from)}
		}
	}
	close(work)
	wg.Wait()
	return brought.Load(), context.Cause(ctx)
}

func (f *fetcher) piece(ctx context.Context, p piece) error {
	got := int64(0)
	err := f.again(ctx, func() error {
		res, err := f.get(ctx, wire.MainFilePath, url.Values{"name": {p.Name}, "from": {strconv.FormatInt(p.from+got, 10)}, "most": {strconv.FormatInt(p.size-got, 10)}})
		if err != nil {
			return err
		}
		defer func() { _ = res.Body.Close() }()
		want := int64(-1)
		if res.ContentLength >= 0 && res.ContentLength <= p.size-got {
			want = got + res.ContentLength
		}
		for {
			n, err := io.CopyN(io.NewOffsetWriter(p.to, p.from+got), res.Body, min(4<<20, p.size-got+1))
			got += n
			f.came(n)
			if errors.Is(err, io.EOF) && got == want {
				return nil
			}
			if werr, ok := errors.AsType[*fs.PathError](err); ok {
				return werr
			}
			if err != nil || got > p.size {
				return devices.ErrUnavailable
			}
		}
	})
	if errors.Is(err, devices.ErrNotFound) && !f.last {
		p.gone.Store(true)
		return nil
	}
	return err
}

// whole puts a file in its place once all of it came.
func (f *fetcher) whole(ctx context.Context, in *incoming) error {
	defer func() { _ = in.to.Close() }()
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if in.gone.Load() {
		return errors.Join(in.to.Close(), f.root.Remove(in.part))
	}
	if f.last {
		sum, err := sumFile(ctx, filepath.Join(f.dir, in.part))
		if err != nil {
			return err
		}
		if sum != in.Sum {
			return errDiffers
		}
		if err := flush(in.to); err != nil {
			return err
		}
	}
	at := filepath.FromSlash(in.Name)
	return errors.Join(in.to.Close(), f.root.MkdirAll(filepath.Dir(at), 0o700), f.root.Rename(in.part, at), f.dated(in.MainFile))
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
