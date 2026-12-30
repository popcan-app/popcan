package skills

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skillfiles"
)

// maxStorageRead keeps one answer, also as base64, under the size of a value.
const maxStorageRead = 2 << 20

type StorageFile struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
	At    int64  `json:"at"`
}

func storageErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, skillfiles.ErrPath), errors.Is(err, skillfiles.ErrQuota), errors.Is(err, skillfiles.ErrFull), errors.Is(err, skillfiles.ErrNotFound), errors.Is(err, skillfiles.ErrStorage):
		return fmt.Errorf("%w: %w", scripthost.ErrScript, err)
	}
	return toolErr(err)
}

func storageFile(f skillfiles.File) StorageFile {
	return StorageFile{Path: f.Path, Bytes: f.Bytes, At: f.At * 1000}
}

// storageModule is a skill's folder outside git. What the server typed lately never lands in it.
func storageModule(st *skillfiles.Store, slug string, hide func([]byte) []byte) scripthost.Module {
	const need = "storage"
	with := func(f func(a []any, p string) (any, error)) func(context.Context, []any) (any, error) {
		return func(_ context.Context, a []any) (any, error) {
			p, err := str(a, 0)
			if err != nil {
				return nil, err
			}
			if st == nil {
				return nil, toolErr(agenttools.ErrUnavailable)
			}
			return f(a, p)
		}
	}
	return scripthost.Module{
		"defineBackup": defineJS("backup"),
		"write": {Need: need, Call: with(func(a []any, p string) (any, error) {
			text, err := str(a, 1)
			if err != nil {
				return nil, err
			}
			var o struct {
				Encoding string `json:"encoding"`
				Append   bool   `json:"append"`
			}
			if err := optObject(a, 2, &o); err != nil {
				return nil, errArgs
			}
			data := []byte(text)
			switch o.Encoding {
			case "", "text":
			case "base64":
				if data, err = base64.StdEncoding.DecodeString(text); err != nil {
					return nil, errArgs
				}
			default:
				return nil, errArgs
			}
			if hide != nil {
				data = hide(data)
			}
			f, err := st.Write(slug, p, data, o.Append)
			if err != nil {
				return nil, storageErr(err)
			}
			return storageFile(f), nil
		})},
		"read": {Need: need, Call: with(func(a []any, p string) (any, error) {
			o := struct {
				Encoding string `json:"encoding"`
				Offset   int64  `json:"offset"`
				Limit    int64  `json:"limit"`
			}{Limit: maxStorageRead}
			if err := optObject(a, 1, &o); err != nil || o.Offset < 0 || o.Limit < 1 || o.Limit > maxStorageRead {
				return nil, fmt.Errorf("%w: storage.read takes an offset from 0 and a limit up to %d bytes", scripthost.ErrScript, maxStorageRead)
			}
			b, size, err := st.Read(slug, p, o.Offset, o.Limit)
			if err != nil {
				return nil, storageErr(err)
			}
			return piece(b, size, o.Offset, o.Limit, o.Encoding)
		})},
		"stat": {Need: need, Call: with(func(_ []any, p string) (any, error) {
			f, err := st.Stat(slug, p)
			if errors.Is(err, skillfiles.ErrNotFound) {
				return nil, nil
			}
			if err != nil {
				return nil, storageErr(err)
			}
			return storageFile(f), nil
		})},
		"remove": {Need: need, Call: with(func(_ []any, p string) (any, error) {
			ok, err := st.Remove(slug, p)
			return ok, storageErr(err)
		})},
		"list": {Need: need, Call: func(_ context.Context, a []any) (any, error) {
			if st == nil {
				return nil, toolErr(agenttools.ErrUnavailable)
			}
			glob := "**"
			if len(a) > 0 && a[0] != nil {
				var err error
				if glob, err = str(a, 0); err != nil || !declare.ValidGlob(glob) {
					return nil, storageErr(skillfiles.ErrPath)
				}
			}
			all, err := st.Matching(slug, []string{glob})
			if err != nil {
				return nil, storageErr(err)
			}
			out := []StorageFile{}
			for _, f := range all[:min(len(all), skillfiles.MaxList)] {
				out = append(out, storageFile(f))
			}
			return out, nil
		}},
	}
}

// piece is what reading a part of a file answers. A part of a text ends with a whole character.
func piece(b []byte, size, offset, limit int64, encoding string) (any, error) {
	out := map[string]any{"bytes": size}
	if encoding != "base64" {
		for range utf8.UTFMax - 1 {
			if utf8.Valid(b) || offset+int64(len(b)) >= size && int64(len(b)) < limit {
				break
			}
			b = b[:len(b)-1]
		}
	}
	if next := offset + int64(len(b)); next < size && len(b) > 0 {
		out["next"] = next
	}
	switch encoding {
	case "base64":
		out["data"] = base64.StdEncoding.EncodeToString(b)
	case "", "text":
		if !utf8.Valid(b) {
			return nil, fmt.Errorf(`%w: the file is not text here; read it with { encoding: "base64" }`, scripthost.ErrScript)
		}
		out["data"] = string(b)
	default:
		return nil, errArgs
	}
	return out, nil
}

// testStorage gives a test file a storage of its own that starts empty.
func (s *Service) testStorage() (scripthost.Module, func()) {
	dir, err := s.scratch("popcan-skill-storage-")
	if err != nil {
		return storageModule(nil, "test", nil), func() {}
	}
	st := skillfiles.New(dir, skillfiles.Limits{Bytes: 16 << 20, Files: 1000, Total: 16 << 20})
	m := storageModule(st, "test", nil)
	for _, name := range []string{"write", "stat"} {
		f, call := m[name], m[name].Call
		f.Call = func(ctx context.Context, a []any) (any, error) {
			v, err := call(ctx, a)
			if x, ok := v.(StorageFile); ok {
				x.At = fixedTestClock().UnixMilli()
				return x, err
			}
			return v, err
		}
		m[name] = f
	}
	return m, func() { _ = os.RemoveAll(dir) }
}

// SweepStorage clears what interrupted writes left, once a start.
func (s *Service) SweepStorage() {
	if s.deps.Storage != nil {
		s.deps.Storage.Sweep(s.now().Add(-time.Hour))
	}
}
