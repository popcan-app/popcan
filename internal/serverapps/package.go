package serverapps

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/workspace"
)

// maxEntries leaves room for the folders and what a computer adds of its own.
const maxEntries = 4 * spec.MaxFiles

func (m *Manager) Export(ctx context.Context, app, version string, answers bool) ([]byte, error) {
	f, err := m.o.Files.Get(ctx, app, version)
	if err != nil {
		return nil, err
	}
	guide, err := m.o.Files.Guide(ctx, app)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	add := func(name string, data []byte, run bool) error {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(0o644)
		if run {
			h.SetMode(0o755)
		}
		w, err := z.CreateHeader(h)
		if err == nil {
			_, err = w.Write(data)
		}
		return err
	}
	given := ""
	if answers {
		if given, err = workspace.EncodeAnswers(f.Answers); err != nil {
			return nil, err
		}
	}
	for _, x := range [][2]string{{workspace.ComposeFile, f.Compose}, {workspace.OverrideFile, f.Override}, {workspace.AnswersFile, given}, {workspace.ServerGuide, guide}} {
		if x[1] == "" {
			continue
		}
		if err := add(x[0], []byte(x[1]), false); err != nil {
			return nil, err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(f.Own)) {
		data, err := m.o.Files.Data(ctx, app, version, name)
		if err != nil {
			return nil, err
		}
		if err := add(ownFolder+name, data, f.Own[name].Run); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// Import takes the files of a package in place of all the app has. Its GUIDE.md stays out: agents would read the words of
// a stranger as ours.
func (m *Manager) Import(ctx context.Context, app string, packed []byte, by By) (ServerAppPackage, error) {
	if !by.Owner {
		return ServerAppPackage{}, ErrYes
	}
	if !compose.ValidName(app) {
		return ServerAppPackage{}, ErrInvalid
	}
	f, err := unpack(packed)
	if err != nil {
		return ServerAppPackage{}, err
	}
	out := ServerAppPackage{Answers: f.Answers != nil}
	now, err := m.o.Files.Get(ctx, app, "")
	if err != nil && !errors.Is(err, ErrNotFound) {
		return out, err
	}
	if !out.Answers {
		f.Answers = now.Answers
	}
	out.Kept, err = m.putDraft(ctx, app, f, by, "")
	return out, err
}

func unpack(packed []byte) (ServerAppFiles, error) {
	f := ServerAppFiles{Own: map[string]OwnFile{}}
	if len(packed) > MaxPackage {
		return f, ErrFilesFull
	}
	z, err := zip.NewReader(bytes.NewReader(packed), int64(len(packed)))
	if err != nil {
		return f, ErrInvalid
	}
	if len(z.File) > maxEntries {
		return f, ErrFilesFull
	}
	seen, left := map[string]bool{}, int64(spec.MaxFilesBytes)
	for _, e := range z.File {
		name, mode := e.Name, e.Mode()
		if strings.HasPrefix(name, "__MACOSX/") || path.Base(name) == ".DS_Store" {
			continue
		}
		if mode.IsDir() {
			continue
		}
		if mode&fs.ModeType != 0 || seen[name] {
			return f, ErrInvalid
		}
		seen[name] = true
		own, mine := strings.CutPrefix(name, ownFolder)
		most := int64(MaxText)
		switch {
		case mine:
			most = spec.MaxFile
		case name == workspace.ServerGuide || name == workspace.ServerNotes:
			continue
		case !slices.Contains(workspace.PlanFiles(), name):
			return f, ErrName
		}
		data, err := unpacked(e, most)
		if err != nil {
			return f, err
		}
		if mine {
			if left -= int64(len(data)); left < 0 || len(f.Own) >= spec.MaxFiles {
				return f, ErrFilesFull
			}
			if err := place(f.Own, own, newOwn(data, mode&0o111 != 0)); err != nil {
				return f, err
			}
			continue
		}
		switch name {
		case workspace.ComposeFile:
			f.Compose = string(data)
		case workspace.OverrideFile:
			f.Override = string(data)
		case workspace.AnswersFile:
			if f.Answers, err = workspace.ParseAnswers(string(data)); err != nil {
				return f, ErrInvalid
			}
		}
	}
	if f.Compose == "" {
		return f, ErrInvalid
	}
	return f, nil
}

// unpacked counts what comes out and believes no size the package names.
func unpacked(e *zip.File, most int64) ([]byte, error) {
	r, err := e.Open()
	if err != nil {
		return nil, ErrInvalid
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, most+1))
	if int64(len(b)) > most {
		return nil, ErrFilesFull
	}
	if err != nil {
		return nil, ErrInvalid
	}
	return b, nil
}
