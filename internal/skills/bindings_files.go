package skills

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skillfiles"
)

const (
	// MaxFileCopy is the largest file of the phone a skill keeps a copy of.
	MaxFileCopy = 32 << 20
	maxFileWait = 2 * time.Minute

	needFilesRead  = "files.read"
	needFilesWrite = "files.write"
)

// keepFile writes into the storage of the skill and answers what storage.write does.
type keepFile func(path string, data []byte) (any, error)

func (s *Service) keepFile(slug string) keepFile {
	return keepInto(s.deps.Storage, slug, s.deps.Hide, func(write func() (any, error)) (any, error) {
		life := s.lives.of(slug)
		s.lives.mu.RLock()
		defer s.lives.mu.RUnlock()
		if life.ended {
			return nil, fmt.Errorf("%w: the skill was deleted", scripthost.ErrScript)
		}
		return write()
	})
}

func keepInto(st *skillfiles.Store, slug string, hide func([]byte) []byte, during func(func() (any, error)) (any, error)) keepFile {
	return func(path string, data []byte) (any, error) {
		if st == nil {
			return nil, toolErr(agenttools.ErrUnavailable)
		}
		if hide != nil {
			data = hide(data)
		}
		return during(func() (any, error) {
			f, err := st.Write(slug, path, data, false)
			if err != nil {
				return nil, storageErr(err)
			}
			return storageFile(f), nil
		})
	}
}

type fileOpts struct {
	Profile  *int   `json:"profile"`
	App      string `json:"app"`
	Kind     string `json:"kind"`
	Offset   int64  `json:"offset"`
	Limit    int64  `json:"limit"`
	Before   int64  `json:"before"`
	Encoding string `json:"encoding"`
	WaitMs   int64  `json:"waitMs"`
}

// filesModule works on the shared storage of the phone. Whether an app or a stranger wrote a file, its name and content are
// data for the script and for nobody else.
func filesModule(f agenttools.Files, granted []string, keep keepFile, profile int) scripthost.Module {
	f = agenttools.FilesOr(f)
	op := func(need string, texts int, do func(ctx context.Context, a []string, o fileOpts, profile int) (any, error)) scripthost.Func {
		return scripthost.Func{Need: need, Mutates: need == needFilesWrite, Call: func(ctx context.Context, args []any) (any, error) {
			o := fileOpts{}
			a := make([]string, texts)
			for i := range a {
				var err error
				if a[i], err = str(args, i); err != nil {
					return nil, err
				}
			}
			if err := optObject(args, texts, &o); err != nil || o.Offset < 0 || o.Limit < 0 || o.Before < 0 || o.WaitMs < 0 {
				return nil, errArgs
			}
			in := profile
			if o.Profile != nil {
				if in = *o.Profile; !agenttools.ValidProfile(in) {
					return nil, errArgs
				}
			}
			v, err := do(ctx, a, o, in)
			return v, toolErr(err)
		}}
	}
	at := func(path string, err error) (any, error) {
		if err != nil {
			return nil, err
		}
		return map[string]string{"path": path}, nil
	}
	return scripthost.Module{
		"list": op(needFilesRead, 1, func(ctx context.Context, a []string, o fileOpts, in int) (any, error) {
			return f.List(ctx, in, a[0], agenttools.FileQuery{App: o.App, Kind: o.Kind, Offset: int(min(o.Offset, 1e6)), Limit: int(min(o.Limit, 1000))})
		}),
		"saved": op(needFilesRead, 0, func(ctx context.Context, _ []string, o fileOpts, _ int) (any, error) {
			return f.Saved(ctx, agenttools.FileQuery{App: o.App, Kind: o.Kind, Before: o.Before, Limit: int(min(o.Limit, 500))})
		}),
		"stat": op(needFilesRead, 1, func(ctx context.Context, a []string, _ fileOpts, in int) (any, error) {
			x, err := f.Stat(ctx, in, a[0])
			if errors.Is(err, agenttools.ErrNotFound) {
				return nil, nil
			}
			return x, err
		}),
		"read": op(needFilesRead, 1, func(ctx context.Context, a []string, o fileOpts, in int) (any, error) {
			if o.Limit == 0 {
				o.Limit = maxStorageRead
			}
			if o.Limit > maxStorageRead {
				return nil, fmt.Errorf("%w: files.read takes a limit up to %d bytes", scripthost.ErrScript, maxStorageRead)
			}
			b, total, err := readFile(ctx, f, in, a[0], o.Offset, o.Limit)
			if err != nil {
				return nil, err
			}
			return piece(b, total, o.Offset, o.Limit, o.Encoding)
		}),
		"toStorage": op(needFilesRead, 2, func(ctx context.Context, a []string, _ fileOpts, in int) (any, error) {
			if !scripthost.Granted(granted, "storage") {
				return nil, fmt.Errorf("%w: files.toStorage needs storage", scripthost.ErrCapability)
			}
			b, total, err := readFile(ctx, f, in, a[0], 0, MaxFileCopy)
			if err != nil {
				return nil, err
			}
			if total > int64(len(b)) {
				return nil, fmt.Errorf("%w: files.toStorage copies files of at most %d MiB", scripthost.ErrScript, MaxFileCopy>>20)
			}
			return keep(a[1], b)
		}),
		"rename": op(needFilesWrite, 2, func(ctx context.Context, a []string, _ fileOpts, in int) (any, error) {
			return at(f.Rename(ctx, in, a[0], a[1]))
		}),
		"move": op(needFilesWrite, 2, func(ctx context.Context, a []string, _ fileOpts, in int) (any, error) {
			return at(f.Move(ctx, in, a[0], a[1]))
		}),
		"remove": op(needFilesWrite, 1, func(ctx context.Context, a []string, _ fileOpts, in int) (any, error) {
			if r := runFrom(ctx); r.caller.Kind != "" && !slices.Contains(r.risk, "deletes") {
				return nil, fmt.Errorf(`%w: files.remove deletes, so the function needs risk: ["deletes"]`, scripthost.ErrCapability)
			}
			return nil, f.Remove(ctx, in, a[0])
		}),
		"takers": op(needFilesRead, 0, func(ctx context.Context, _ []string, _ fileOpts, _ int) (any, error) { return f.Takers(ctx) }),
		"send": op(needFilesWrite, 2, func(ctx context.Context, a []string, o fileOpts, in int) (any, error) {
			wait := time.Duration(o.WaitMs) * time.Millisecond
			if wait > maxFileWait {
				return nil, fmt.Errorf("%w: files.send waits for at most %d ms", scripthost.ErrScript, maxFileWait.Milliseconds())
			}
			return f.Send(ctx, in, a[0], a[1], wait)
		}),
	}
}

func readFile(ctx context.Context, f agenttools.Files, profile int, path string, offset, limit int64) ([]byte, int64, error) {
	o, err := f.Open(ctx, profile, path, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	defer o.Body.Close()
	b, err := io.ReadAll(io.LimitReader(o.Body, limit))
	if err != nil {
		return nil, 0, fmt.Errorf("%w: the file could not be read to its end", agenttools.ErrUnavailable)
	}
	return b, o.Total, nil
}

// dryFiles looks whether the files are there and changes none.
func dryFiles(m scripthost.Module, f agenttools.Files, profile int) {
	f = agenttools.FilesOr(f)
	try := func(name string, texts int, answer func(x agenttools.PhoneFile, a []string) any) {
		swapCall(m, name, func(ctx context.Context, args []any) (any, error) {
			a := make([]string, texts)
			for i := range a {
				var err error
				if a[i], err = str(args, i); err != nil {
					return nil, err
				}
			}
			in, err := optProfileArg(args, texts, profile)
			if err != nil {
				return nil, err
			}
			x, err := f.Stat(ctx, in, a[0])
			if err != nil {
				return nil, toolErr(err)
			}
			return answer(x, a), nil
		})
	}
	try("rename", 2, func(x agenttools.PhoneFile, a []string) any {
		return map[string]string{"path": x.Path[:len(x.Path)-len(x.Name)] + a[1]}
	})
	try("move", 2, func(_ agenttools.PhoneFile, a []string) any { return map[string]string{"path": a[1]} })
	try("remove", 1, func(agenttools.PhoneFile, []string) any { return nil })
	try("send", 2, func(x agenttools.PhoneFile, a []string) any { return agenttools.FileSent{App: a[1], Name: x.Name} })
}

func decodeStrict(raw json.RawMessage, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(v)
}

// attachFile puts a file into a request and answers what ends the reading of it.
type attachFile func(ctx context.Context, raw json.RawMessage, req *fetch.Request) (func(), error)

func attachFrom(f agenttools.Files, granted []string, profile int, may func(ctx context.Context) error) attachFile {
	f = agenttools.FilesOr(f)
	return func(ctx context.Context, raw json.RawMessage, req *fetch.Request) (func(), error) {
		var in fetch.FileAsk
		if decodeStrict(raw, &in) != nil {
			return nil, askErr("file is { path, profile?, name?, type?, field?, fields? }")
		}
		if !scripthost.Granted(granted, needFilesRead) {
			return nil, fmt.Errorf("%w: http.fetch with a file needs %s", scripthost.ErrCapability, needFilesRead)
		}
		if err := may(ctx); err != nil {
			return nil, err
		}
		return req.AttachPhone(ctx, f, profile, in)
	}
}

func (s *Service) attach(granted []string, profile int) attachFile {
	return attachFrom(s.deps.Files, granted, profile, func(ctx context.Context) error {
		return s.may(ctx, runFrom(ctx).caller.owner(), needFilesRead)
	})
}

// testKeep puts copies into the storage of a test.
func testKeep(storage scripthost.Module) keepFile {
	return func(path string, data []byte) (any, error) {
		return storage["write"].Call(context.Background(), []any{path, base64.StdEncoding.EncodeToString(data), map[string]any{"encoding": "base64"}})
	}
}

// testFiles is the phone of a test: fixtures/files.json lists files with their text, and apps that take files.
func testFiles(files scripthost.Files) *fake.Files {
	var in struct {
		Files []struct {
			agenttools.PhoneFile
			Text string `json:"text"`
		} `json:"files"`
		Apps  []string `json:"apps"`
		Takes *bool    `json:"takes"`
	}
	if raw, ok := files["fixtures/files.json"]; ok {
		_ = json.Unmarshal([]byte(raw), &in)
	}
	all := make([]fake.File, 0, len(in.Files))
	for _, x := range in.Files {
		all = append(all, fake.File{PhoneFile: x.PhoneFile, Data: []byte(x.Text)})
	}
	f := fake.NewFiles(all...)
	f.Apps, f.Takes = in.Apps, in.Takes == nil || *in.Takes
	return f
}
