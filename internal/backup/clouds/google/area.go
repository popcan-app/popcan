package google

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/clouds/call"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/rest"
)

// area remembers the ids of what it listed and wrote. What it does not know it asks for, so it never says wrongly that
// something is not there.
type area struct {
	d  *drive
	at string

	mu sync.Mutex
	// files are all files of a name, the oldest first.
	files map[string][]item
	// ids are those a cut upload may have used already.
	ids map[string]string
}

func (a *area) List(ctx context.Context, folder string) ([]rest.File, error) {
	parents, err := a.parents(ctx, folder)
	if err != nil {
		return nil, err
	}
	found := map[string][]item{}
	all := make([]string, 0, len(parents))
	for id := range parents {
		all = append(all, id)
	}
	slices.Sort(all)
	for some := range slices.Chunk(all, atOnce) {
		got, err := a.d.ask(ctx, "mimeType != "+quote(folderType)+" and "+below(some))
		if err != nil {
			return nil, err
		}
		for _, f := range got {
			for _, p := range f.Parents {
				if in, ok := parents[p]; ok {
					found[in+"/"+f.Name] = append(found[in+"/"+f.Name], f)
				}
			}
		}
	}
	out := make([]rest.File, 0, len(found))
	a.mu.Lock()
	defer a.mu.Unlock()
	for name, twins := range found {
		a.files[name] = twins
		out = append(out, rest.File{Name: name, Size: twins[0].Size})
	}
	return out, nil
}

// parents are the ids of the folders with the files of one folder of the area, each with its path below the area.
func (a *area) parents(ctx context.Context, folder string) (map[string]string, error) {
	out := map[string]string{}
	ids, err := a.d.folder(ctx, path.Join(a.at, folder))
	if err != nil || len(ids) == 0 {
		return out, err
	}
	if folder != "data" {
		for _, id := range ids {
			out[id] = folder
		}
		return out, nil
	}
	got, err := a.d.ask(ctx, "mimeType = "+quote(folderType)+" and "+below(ids))
	if err != nil {
		return nil, err
	}
	paths := map[string][]string{}
	for _, f := range got {
		if len(f.Name) == 2 {
			out[f.ID] = folder + "/" + f.Name
			paths[f.Name] = append(paths[f.Name], f.ID)
		}
	}
	for name, ids := range paths {
		a.d.know(path.Join(a.at, folder, name), ids)
	}
	return out, nil
}

func (a *area) find(ctx context.Context, name string) ([]item, error) {
	a.mu.Lock()
	got := a.files[name]
	a.mu.Unlock()
	if len(got) > 0 {
		return got, nil
	}
	parents, err := a.d.folder(ctx, path.Join(a.at, path.Dir(name)))
	if err != nil {
		return nil, err
	}
	if len(parents) == 0 {
		return nil, engine.ErrNotFound
	}
	if got, err = a.d.ask(ctx, "name = "+quote(path.Base(name))+" and mimeType != "+quote(folderType)+" and "+below(parents)); err != nil {
		return nil, err
	}
	if len(got) == 0 {
		return nil, engine.ErrNotFound
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.files[name] = got
	return got, nil
}

func (a *area) forget(name string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.files, name)
}

func (a *area) Stat(ctx context.Context, name string) (rest.File, error) {
	got, err := a.find(ctx, name)
	if err != nil {
		return rest.File{}, err
	}
	return rest.File{Name: name, Size: got[0].Size}, nil
}

func (a *area) Open(ctx context.Context, name string, offset, length int64) (io.ReadCloser, error) {
	for again := false; ; again = true {
		got, err := a.find(ctx, name)
		if err != nil {
			return nil, err
		}
		if offset+max(length, 1) > got[0].Size {
			return nil, engine.ErrDamaged
		}
		res, err := a.d.call.Do(ctx, func(ctx context.Context) (*http.Request, error) { //nolint:bodyclose // its reader closes it
			r, err := get(filesAt + "/" + url.PathEscape(got[0].ID) + "?alt=media&acknowledgeAbuse=false")(ctx)
			if part := call.Range(offset, length); err == nil && part != "" {
				r.Header.Set("Range", part)
			}
			return r, err
		})
		if errors.Is(err, engine.ErrNotFound) && !again {
			a.forget(name)
			continue
		}
		if err != nil {
			return nil, err
		}
		return call.Part(res.Body, res.StatusCode == http.StatusOK, offset, length)
	}
}

func (a *area) Put(ctx context.Context, name string, size int64, from io.Reader) error {
	a.mu.Lock()
	there, id := a.files[name], a.ids[name]
	a.mu.Unlock()
	if len(there) > 0 && there[0].Size == size {
		return nil
	}
	parent, err := a.d.folderMade(ctx, strings.TrimSuffix(path.Join(a.at, path.Dir(name)), "/."))
	if err != nil {
		return err
	}
	if id == "" {
		if id, err = a.d.newID(ctx); err != nil {
			return err
		}
		a.mu.Lock()
		a.ids[name] = id
		a.mu.Unlock()
	}
	m := meta{ID: id, Name: path.Base(name), Parents: []string{parent}}
	if size <= small {
		raw, err := call.All(from, size)
		if err != nil {
			return err
		}
		err = a.d.putSmall(ctx, m, fileType, raw)
		return a.did(name, m, size, err)
	}
	return a.did(name, m, size, a.d.putLarge(ctx, m, size, from))
}

func (a *area) did(name string, m meta, size int64, err error) error {
	if err == nil {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.files[name] = []item{{ID: m.ID, Name: m.Name, Size: size, Parents: m.Parents}}
		delete(a.ids, name)
	}
	return err
}

func (d *drive) putLarge(ctx context.Context, m meta, size int64, from io.Reader) error {
	about, _ := json.Marshal(m)
	res, err := d.call.Do(ctx, func(ctx context.Context) (*http.Request, error) {
		r, err := send(http.MethodPost, uploadAt+"?uploadType=resumable&fields=id", "application/json; charset=UTF-8", about)(ctx)
		if err == nil {
			r.Header.Set("X-Upload-Content-Type", fileType)
			r.Header.Set("X-Upload-Content-Length", itoa(size))
		}
		return r, err
	})
	if errors.Is(err, errThere) {
		return nil
	}
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	to, err := url.Parse(res.Header.Get("Location"))
	if err != nil || to.Scheme != "https" || !clouds.Ends(to.Hostname(), ".googleapis.com") {
		return engine.ErrPlaceGone
	}
	return d.upload(to.String(), size).Go(ctx, from)
}

func (d *drive) upload(to string, size int64) call.Upload {
	put := func(ctx context.Context, c call.Caller, content string, piece []byte) (int64, error) {
		res, err := c.Do(ctx, func(ctx context.Context) (*http.Request, error) {
			r, err := send(http.MethodPut, to, fileType, piece)(ctx)
			if err == nil {
				r.Header.Set("Content-Range", content)
			}
			return r, err
		})
		switch {
		case errors.Is(err, errThere):
			return size, nil
		case errors.Is(err, engine.ErrNotFound):
			// The upload is over at Google and has to begin again.
			return 0, call.ErrAgain
		case err != nil:
			return 0, err
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusPermanentRedirect {
			return size, nil
		}
		_, last, _ := strings.Cut(res.Header.Get("Range"), "-")
		return number(last) + 1, nil
	}
	once := d.call
	once.Once = true
	return call.Upload{
		Size: size, Wait: d.call.Wait,
		Send: func(ctx context.Context, at int64, piece []byte) (int64, error) {
			return put(ctx, once, call.Content(at, int64(len(piece)), size), piece)
		},
		Has: func(ctx context.Context) (int64, error) { return put(ctx, d.call, "bytes */"+itoa(size), nil) },
	}
}

func (a *area) Remove(ctx context.Context, name string) error {
	got, err := a.find(ctx, name)
	if errors.Is(err, engine.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, f := range got {
		err := a.d.call.JSON(ctx, func(ctx context.Context) (*http.Request, error) {
			return http.NewRequestWithContext(ctx, http.MethodDelete, filesAt+"/"+url.PathEscape(f.ID), nil)
		}, nil)
		if err != nil && !errors.Is(err, engine.ErrNotFound) {
			return err
		}
	}
	a.forget(name)
	return nil
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func number(s string) int64 {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return -1
	}
	return n
}
