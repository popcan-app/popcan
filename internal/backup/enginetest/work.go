package enginetest

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

func (f *Fake) folder(folder, volume string) (string, error) {
	if volume == "" {
		return folder, nil
	}
	if at := f.volumes[volume]; at != "" {
		return at, nil
	}
	if f.Volumes != "" {
		at := filepath.Join(f.Volumes, volume)
		return at, os.MkdirAll(at, 0o700)
	}
	return "", engine.ErrCannotRun
}

func (f *Fake) Backup(ctx context.Context, a engine.Area, src engine.Source, tags []string, said func(engine.Progress)) (engine.Snapshot, error) {
	if err := errors.Join(src.Check(), engine.CheckTags(tags)); err != nil {
		return engine.Snapshot{}, err
	}
	var out engine.Snapshot
	err := f.do(ctx, Backup, a, nil, func(ar *area) error {
		s := snapshot{ID: f.id(), At: f.Now(), Tags: slices.Clone(tags)}
		s.first = s.ID
		read := map[string][]byte{}
		if err := f.read(ctx, src, &s, read); err != nil {
			return err
		}
		for id, data := range read {
			if !ar.index[id] {
				ar.index[id], ar.blobs[id] = true, blob{data: data}
				s.Added += int64(len(data))
			}
		}
		if s.Unread == 0 && f.failure(a.Name, Backup) != nil {
			s.Unread = 1
		}
		out = s.Snapshot
		out.Tags = slices.Clone(tags)
		s.Unread = 0
		ar.snaps = append(ar.snaps, s)
		if out.Unread > 0 {
			return engine.ErrPartly
		}
		return nil
	})
	if err != nil && !errors.Is(err, engine.ErrPartly) {
		return engine.Snapshot{}, err
	}
	tell(said, out.Files, out.Size)
	return out, err
}

func tell(said func(engine.Progress), files, size int64) {
	if said != nil {
		said(engine.Progress{TotalFiles: files, TotalBytes: size})
		said(engine.Progress{Files: files, TotalFiles: files, Bytes: size, TotalBytes: size})
	}
}

func (f *Fake) read(ctx context.Context, src engine.Source, s *snapshot, read map[string][]byte) error {
	add := func(n node, data []byte) {
		n.blob = hash(data)
		read[n.blob] = data
		s.tree = append(s.tree, n)
		s.Files++
		s.Size += int64(len(data))
	}
	if d := src.Dump; d != nil {
		out, err := exec.CommandContext(ctx, d.Command[0], d.Command[1:]...).Output()
		if ctx.Err() != nil {
			return cut(ctx)
		}
		if err != nil {
			return engine.ErrSource
		}
		add(node{name: d.Name, mode: 0o644, at: s.At}, out)
		return nil
	}
	root, err := f.folder(src.Folder, src.Volume)
	if err != nil {
		return err
	}
	skip := func() error {
		s.Unread++
		return nil
	}
	err = filepath.WalkDir(root, func(at string, _ fs.DirEntry, err error) error {
		if at == root && (err != nil || src.Volume == "") {
			return err
		}
		if err != nil {
			return skip()
		}
		in, err := os.Lstat(at)
		if err != nil {
			return skip()
		}
		name, err := filepath.Rel(root, at)
		if err != nil {
			return err
		}
		if name = filepath.ToSlash(name); src.Volume != "" {
			name = path.Join(engine.VolumeFolder, name)
		}
		n := node{name: name, mode: in.Mode(), at: in.ModTime()}
		switch {
		case in.Mode().IsRegular():
			data, err := os.ReadFile(at)
			if err != nil {
				return skip()
			}
			add(n, data)
		case in.Mode()&fs.ModeSymlink != 0:
			if n.link, err = os.Readlink(at); err != nil {
				return err
			}
			s.tree = append(s.tree, n)
		case in.IsDir():
			s.tree = append(s.tree, n)
		}
		return nil
	})
	if err != nil || len(s.tree) == 0 || src.Volume != "" && len(s.tree) == 1 {
		return engine.ErrSource
	}
	return nil
}

func (f *Fake) List(ctx context.Context, a engine.Area) (out []engine.Snapshot, err error) {
	err = f.do(ctx, List, a, nil, func(ar *area) error {
		var err error
		for _, s := range ar.snaps {
			if s.spoilt {
				err = engine.ErrDamaged
				continue
			}
			s.Tags = slices.Clone(s.Tags)
			out = append(out, s.Snapshot)
		}
		slices.SortStableFunc(out, func(a, b engine.Snapshot) int { return a.At.Compare(b.At) })
		return err
	})
	return out, err
}

func (ar *area) snapshot(id string) (snapshot, error) {
	i := slices.IndexFunc(ar.snaps, func(s snapshot) bool { return s.ID == id })
	if i < 0 {
		return snapshot{}, engine.ErrNotFound
	}
	if ar.snaps[i].spoilt {
		return snapshot{}, engine.ErrDamaged
	}
	return ar.snaps[i], nil
}

func (ar *area) data(n node) ([]byte, error) {
	b, ok := ar.blobs[n.blob]
	if !ok || b.broken {
		return nil, engine.ErrDamaged
	}
	return b.data, nil
}

func (f *Fake) Read(ctx context.Context, a engine.Area, snapshot, name string, limit int64) (out []byte, err error) {
	if err := engine.CheckIDs(snapshot); err != nil {
		return nil, err
	}
	err = f.do(ctx, Read, a, nil, func(ar *area) error {
		s, err := ar.snapshot(snapshot)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(s.tree, func(n node) bool { return n.name == inside(name) && n.blob != "" })
		if i < 0 {
			return engine.ErrNotFound
		}
		data, err := ar.data(s.tree[i])
		if err != nil {
			return err
		}
		if int64(len(data)) > limit {
			return engine.ErrTooLarge
		}
		out = bytes.Clone(data)
		return nil
	})
	return out, err
}

var _ engine.Looker = (*Fake)(nil)

func (f *Fake) Look(ctx context.Context, a engine.Area, snapshot, folder string, limit int) (out []engine.Entry, err error) {
	if err := engine.CheckIDs(snapshot); err != nil {
		return nil, err
	}
	folder = inside(folder)
	err = f.do(ctx, Look, a, nil, func(ar *area) error {
		s, err := ar.snapshot(snapshot)
		if err != nil {
			return err
		}
		found := folder == ""
		out = []engine.Entry{}
		for _, n := range s.tree {
			if n.name == folder && n.mode.IsDir() {
				found = true
			}
			if dir, name := path.Split(n.name); strings.TrimSuffix(dir, "/") == folder {
				e := engine.Entry{Name: name, Dir: n.mode.IsDir()}
				if n.blob != "" {
					e.Size = int64(len(ar.blobs[n.blob].data))
				}
				out = append(out, e)
			}
		}
		switch {
		case !found:
			out, err = nil, engine.ErrNotFound
		case len(out) > limit:
			out, err = nil, engine.ErrTooLarge
		}
		return err
	})
	return out, err
}

func inside(name string) string { return strings.TrimPrefix(path.Clean("/"+name), "/") }

func (f *Fake) Restore(ctx context.Context, a engine.Area, snapshot, folder string, to engine.Target, said func(engine.Progress)) error {
	if err := errors.Join(to.Check(), engine.CheckIDs(snapshot)); err != nil {
		return err
	}
	var files, size int64
	write := func(ar *area, half bool) error {
		s, err := ar.snapshot(snapshot)
		if err != nil {
			return err
		}
		root, err := f.folder(to.Folder, to.Volume)
		if err != nil {
			return err
		}
		tree, below := s.tree, inside(folder)
		if to.Volume != "" {
			below = path.Join(engine.VolumeFolder, below)
		}
		if below != "" {
			if !slices.ContainsFunc(tree, func(n node) bool { return n.name == below && n.mode.IsDir() }) {
				return engine.ErrNotFound
			}
			tree = nil
			for _, n := range s.tree {
				if rest, ok := strings.CutPrefix(n.name, below+"/"); ok {
					n.name = rest
					tree = append(tree, n)
				}
			}
		}
		if half {
			tree = tree[:len(tree)/2]
		}
		if err := os.MkdirAll(root, 0o700); err != nil {
			return engine.ErrRefused
		}
		for _, n := range tree {
			data, err := ar.write(root, n)
			if err != nil {
				return err
			}
			if n.blob != "" {
				files, size = files+1, size+data
			}
		}
		for _, n := range slices.Backward(tree) {
			if n.mode.IsDir() {
				at := filepath.Join(root, filepath.FromSlash(n.name))
				if err := errors.Join(os.Chmod(at, n.mode), os.Chtimes(at, n.at, n.at)); err != nil {
					return err
				}
			}
		}
		return nil
	}
	err := f.do(ctx, Restore, a, func(ar *area) error { return write(ar, true) }, func(ar *area) error { return write(ar, false) })
	if err == nil {
		tell(said, files, size)
	}
	return err
}

func (ar *area) write(root string, n node) (int64, error) {
	at := filepath.Join(root, filepath.FromSlash(n.name))
	if n.mode.IsDir() {
		return 0, os.MkdirAll(at, 0o700)
	}
	if err := os.RemoveAll(at); err != nil {
		return 0, err
	}
	if n.link != "" {
		return 0, os.Symlink(n.link, at)
	}
	data, err := ar.data(n)
	if err != nil {
		return 0, err
	}
	return int64(len(data)), errors.Join(os.WriteFile(at, data, 0o600), os.Chmod(at, n.mode), os.Chtimes(at, n.at, n.at))
}

func (f *Fake) Forget(ctx context.Context, a engine.Area, ids []string) error {
	if err := engine.CheckIDs(ids...); err != nil {
		return err
	}
	drop := func(ids []string) func(*area) error {
		return func(ar *area) error {
			ar.snaps = slices.DeleteFunc(ar.snaps, func(s snapshot) bool { return slices.Contains(ids, s.ID) })
			return nil
		}
	}
	return f.do(ctx, Forget, a, drop(ids[:len(ids)/2]), drop(ids))
}

func (f *Fake) Prune(ctx context.Context, a engine.Area) error {
	return f.do(ctx, Prune, a, nil, func(ar *area) error {
		used := map[string]bool{}
		for _, s := range ar.snaps {
			for _, n := range s.tree {
				used[n.blob] = true
			}
		}
		for id := range ar.index {
			if !used[id] {
				delete(ar.index, id)
				delete(ar.blobs, id)
			}
		}
		return nil
	})
}

func (f *Fake) Check(ctx context.Context, a engine.Area, part, of int) (r engine.Report, err error) {
	if of < 0 || of > engine.MostParts || of > 0 && (part < 1 || part > of) {
		return r, engine.ErrInvalid
	}
	err = f.do(ctx, Check, a, nil, func(ar *area) error {
		for id := range ar.index {
			b, ok := ar.blobs[id]
			if !ok || b.broken && of > 0 && share(id, of) == part {
				r.Packs = append(r.Packs, id)
			}
		}
		slices.Sort(r.Packs)
		for _, s := range ar.snaps {
			if s.spoilt {
				r.Lost = append(r.Lost, s.ID)
			}
			if s.spoilt || slices.ContainsFunc(s.tree, func(n node) bool {
				return n.blob != "" && (!ar.index[n.blob] || slices.Contains(r.Packs, n.blob))
			}) {
				r.Snapshots = append(r.Snapshots, s.ID)
			}
		}
		if !r.Clean() {
			return engine.ErrDamaged
		}
		return nil
	})
	return r, err
}

func share(id string, of int) int {
	n := 0
	for _, c := range []byte(id) {
		n = (n*31 + int(c)) % of
	}
	return n + 1
}

func (f *Fake) Repair(ctx context.Context, a engine.Area, r engine.Report) error {
	if err := engine.CheckIDs(r.Packs...); err != nil {
		return err
	}
	return f.do(ctx, Repair, a, nil, func(ar *area) error {
		ar.snaps = slices.DeleteFunc(ar.snaps, func(s snapshot) bool { return s.spoilt && slices.Contains(r.Lost, s.ID) })
		for _, id := range r.Packs {
			delete(ar.blobs, id)
		}
		for id := range ar.index {
			if _, ok := ar.blobs[id]; !ok {
				delete(ar.index, id)
			}
		}
		return nil
	})
}

func (f *Fake) Size(ctx context.Context, a engine.Area) (n int64, err error) {
	err = f.do(ctx, Size, a, nil, func(ar *area) error {
		for _, b := range ar.blobs {
			n += int64(len(b.data))
		}
		return nil
	})
	return n, err
}

func (f *Fake) Copy(ctx context.Context, from, to engine.Area, ids []string) error {
	if err := errors.Join(engine.CheckPair(from, to), engine.CheckIDs(ids...)); err != nil {
		return err
	}
	if err := f.wait(ctx, from.Name); err != nil {
		return err
	}
	bring := func(ids []string) func(*area) error {
		return func(ar *area) error {
			if err := f.failure(from.Name, Copy); err != nil {
				return err
			}
			src, err := f.open(from)
			if err != nil {
				return err
			}
			for _, id := range ids {
				s, err := src.snapshot(id)
				if err != nil {
					return err
				}
				if slices.ContainsFunc(ar.snaps, func(x snapshot) bool { return x.first == s.first }) {
					continue
				}
				for _, n := range s.tree {
					if n.blob == "" || ar.index[n.blob] {
						continue
					}
					data, err := src.data(n)
					if err != nil {
						return err
					}
					ar.index[n.blob], ar.blobs[n.blob] = true, blob{data: data}
				}
				s.ID = f.id()
				ar.snaps = append(ar.snaps, s)
			}
			return nil
		}
	}
	return f.do(ctx, Copy, to, bring(ids[:len(ids)/2]), bring(ids))
}

func (f *Fake) Unlock(ctx context.Context, a engine.Area) error {
	return f.do(ctx, Unlock, a, nil, func(ar *area) error {
		ar.lock = free
		return nil
	})
}

func largest(blobs map[string]blob) string {
	out := ""
	for id, b := range blobs {
		if out == "" || cmp.Or(cmp.Compare(len(b.data), len(blobs[out].data)), strings.Compare(id, out)) > 0 {
			out = id
		}
	}
	return out
}
