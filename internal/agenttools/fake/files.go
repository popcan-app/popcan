package fake

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
)

// File is a file of the fake phone.
type File struct {
	agenttools.PhoneFile
	Data []byte
}

// Files is a phone's storage in memory. Apps are the server apps that take files, Takes whether they take them away.
type Files struct {
	Apps  []string
	Takes bool

	mu    sync.Mutex
	files []File
	sent  map[string][]byte
}

var _ agenttools.Files = (*Files)(nil)

func NewFiles(files ...File) *Files {
	f := &Files{sent: map[string][]byte{}}
	for _, x := range files {
		x.Name, x.Size = path.Base(x.Path), int64(len(x.Data))
		f.files = append(f.files, x)
	}
	return f
}

// Sent are the files the apps got, by app and name.
func (f *Files) Sent() map[string][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string][]byte{}
	for k, v := range f.sent {
		out[k] = v
	}
	return out
}

func (f *Files) at(profile int, p string) (int, error) {
	i := slices.IndexFunc(f.files, func(x File) bool { return x.Profile == profile && x.Path == path.Clean(p) })
	if i < 0 {
		return 0, fmt.Errorf("%w: there is no such file", agenttools.ErrNotFound)
	}
	return i, nil
}

func match(x File, q agenttools.FileQuery) bool {
	return (q.App == "" || q.App == x.App) && (q.Kind == "" || q.Kind == x.Saved)
}

func (f *Files) List(_ context.Context, profile int, folder string, q agenttools.FileQuery) (agenttools.PhoneFolder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := agenttools.PhoneFolder{Path: path.Clean(folder), Files: []agenttools.PhoneFile{}}
	for _, x := range f.files {
		if x.Profile == profile && path.Dir(x.Path) == out.Path && match(x, q) {
			out.Files = append(out.Files, x.PhoneFile)
		}
	}
	out.Total = len(out.Files)
	return out, nil
}

func (f *Files) Saved(_ context.Context, q agenttools.FileQuery) ([]agenttools.PhoneFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []agenttools.PhoneFile{}
	for _, x := range f.files {
		if x.Saved != "" && match(x, q) {
			out = append(out, x.PhoneFile)
		}
	}
	return out, nil
}

func (f *Files) Stat(_ context.Context, profile int, p string) (agenttools.PhoneFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i, err := f.at(profile, p)
	if err != nil {
		return agenttools.PhoneFile{}, err
	}
	return f.files[i].PhoneFile, nil
}

func (f *Files) Open(_ context.Context, profile int, p string, offset, size int64) (agenttools.OpenFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i, err := f.at(profile, p)
	if err != nil {
		return agenttools.OpenFile{}, err
	}
	all := f.files[i].Data
	b := all[min(offset, int64(len(all))):]
	if size > 0 {
		b = b[:min(size, int64(len(b)))]
	}
	return agenttools.OpenFile{Body: io.NopCloser(bytes.NewReader(b)), Size: int64(len(b)), Total: int64(len(all))}, nil
}

func (f *Files) Rename(ctx context.Context, profile int, p, name string) (string, error) {
	if name == "" || strings.Contains(name, "/") {
		return "", fmt.Errorf("%w: invalid path", agenttools.ErrInvalid)
	}
	return f.Move(ctx, profile, p, path.Join(path.Dir(p), name))
}

func (f *Files) Move(_ context.Context, profile int, p, to string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i, err := f.at(profile, p)
	if err != nil {
		return "", err
	}
	to = path.Clean(to)
	if j, err := f.at(profile, to); err == nil && i != j {
		return "", fmt.Errorf("%w: something with this name is there already", agenttools.ErrInvalid)
	}
	f.files[i].Path, f.files[i].Name = to, path.Base(to)
	return to, nil
}

func (f *Files) Remove(_ context.Context, profile int, p string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	i, err := f.at(profile, p)
	if err == nil {
		f.files = slices.Delete(f.files, i, i+1)
	}
	return err
}

func (f *Files) Takers(context.Context) ([]agenttools.FileTaker, error) {
	out := []agenttools.FileTaker{}
	for _, a := range f.Apps {
		out = append(out, agenttools.FileTaker{App: a, Title: a})
	}
	return out, nil
}

func (f *Files) Send(_ context.Context, profile int, p, app string, wait time.Duration) (agenttools.FileSent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i, err := f.at(profile, p)
	if err != nil {
		return agenttools.FileSent{}, err
	}
	if !slices.Contains(f.Apps, app) {
		return agenttools.FileSent{}, fmt.Errorf("%w: the app takes no files", agenttools.ErrInvalid)
	}
	f.sent[app+"/"+f.files[i].Name] = f.files[i].Data
	return agenttools.FileSent{App: app, Name: f.files[i].Name, Taken: f.Takes && wait > 0}, nil
}
