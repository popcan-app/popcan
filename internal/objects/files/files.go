package files

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/storepics"
)

type Options struct {
	Gate objects.Gate
	Now  func() time.Time
}

const (
	uploadPrefix = "upl_"
	// maxParts is what S3 takes in one upload.
	maxParts   = 10_000
	maxUploads = 32
	uploadLife = 24 * time.Hour
	maxName    = 1024
	page       = 1000
	// maxCount ends a count: more is said instead.
	maxCount = 200_000
	maxSmall = 8 << 20
	smallPx  = 320
	maxType  = 200
)

type upload struct {
	turn  sync.Mutex
	in    objects.BucketUploadStart
	u     objects.Upload
	parts []objects.Part
	done  int64
	used  time.Time
}

type service struct {
	c   objects.Client
	now func() time.Time

	mu  sync.Mutex
	ups map[string]*upload
}

func New(o Options) objects.FileService {
	if o.Now == nil {
		o.Now = time.Now
	}
	s := &service{now: o.Now, ups: map[string]*upload{}}
	if o.Gate != nil {
		s.c = o.Gate.Inside()
	}
	return s
}

func valid(name string) bool {
	if name == "" || len(name) > maxName || !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) || strings.HasPrefix(name, "/") || strings.Contains(name, "//") {
		return false
	}
	return !slices.ContainsFunc(strings.Split(name, "/"), func(p string) bool { return p == "." || p == ".." })
}

func isFile(name string) bool { return valid(name) && !strings.HasSuffix(name, "/") && !hidden(name) }

func isFolder(name string) bool { return valid(name) && strings.HasSuffix(name, "/") }

func hidden(name string) bool { return strings.HasPrefix(name, objects.Mark) }

func (s *service) Files(ctx context.Context, bucket string, in objects.BucketFilesAsk) (objects.BucketFiles, error) {
	if in.Folder != "" && !isFolder(in.Folder) || len(in.Begins) > maxName || strings.Contains(in.Begins, "/") {
		return objects.BucketFiles{}, objects.ErrInvalid
	}
	p, err := s.c.List(ctx, bucket, in.Folder+in.Begins, "/", in.Next, min(cmp.Or(max(in.Most, 0), page), page))
	if err != nil {
		return objects.BucketFiles{}, err
	}
	out := objects.BucketFiles{Folders: []string{}, Files: []objects.BucketFile{}, Next: p.Next}
	for _, f := range p.Folders {
		if f != in.Folder {
			out.Folders = append(out.Folders, f)
		}
	}
	for _, o := range p.Objects {
		if o.Key != in.Folder && !hidden(o.Key) {
			out.Files = append(out.Files, file(o))
		}
	}
	return out, nil
}

func file(o objects.Object) objects.BucketFile {
	f := objects.BucketFile{Name: o.Key, Size: o.Size}
	if !o.Changed.IsZero() {
		f.Changed = o.Changed.Unix()
	}
	return f
}

func check(in objects.BucketNames) error {
	if len(in.Files)+len(in.Folders) == 0 || slices.ContainsFunc(in.Files, func(n string) bool { return !isFile(n) }) ||
		slices.ContainsFunc(in.Folders, func(n string) bool { return !isFolder(n) }) {
		return objects.ErrInvalid
	}
	return nil
}

// walk gives every file below a folder, page by page, until do says no.
func (s *service) walk(ctx context.Context, bucket, folder string, do func([]objects.Object) (bool, error)) error {
	for next := ""; ; {
		p, err := s.c.List(ctx, bucket, folder, "", next, page)
		if err != nil {
			return err
		}
		if more, err := do(p.Objects); err != nil || !more || p.Next == "" || p.Next == next {
			return err
		}
		next = p.Next
	}
}

func within(name string, folders []string) bool {
	return slices.ContainsFunc(folders, func(f string) bool { return strings.HasPrefix(name, f) })
}

func (s *service) Count(ctx context.Context, bucket string, in objects.BucketNames) (objects.BucketCount, error) {
	if err := check(in); err != nil {
		return objects.BucketCount{}, err
	}
	out := objects.BucketCount{}
	for i, n := range in.Files {
		if within(n, in.Folders) || slices.Contains(in.Files[:i], n) {
			continue
		}
		o, err := s.c.Head(ctx, bucket, n)
		if errors.Is(err, objects.ErrNotFound) {
			continue
		}
		if err != nil {
			return out, err
		}
		out.Files, out.Bytes = out.Files+1, out.Bytes+o.Size
	}
	for i, f := range in.Folders {
		if within(f, in.Folders[:i]) || within(f, in.Folders[i+1:]) {
			continue
		}
		err := s.walk(ctx, bucket, f, func(all []objects.Object) (bool, error) {
			for _, o := range all {
				if !hidden(o.Key) {
					out.Files, out.Bytes = out.Files+1, out.Bytes+o.Size
				}
			}
			out.More = out.Files >= maxCount
			return !out.More, nil
		})
		if err != nil || out.More {
			return out, err
		}
	}
	return out, nil
}

func (s *service) Open(ctx context.Context, bucket, name string, small bool) (io.ReadCloser, objects.Object, error) {
	if !isFile(name) {
		return nil, objects.Object{}, objects.ErrInvalid
	}
	f, o, err := s.c.Get(ctx, bucket, name, objects.Range{})
	if err != nil || !small {
		return f, o, err
	}
	defer func() { _ = f.Close() }()
	if o.Size > maxSmall {
		return nil, o, objects.ErrUnsupported
	}
	data, err := io.ReadAll(io.LimitReader(f, maxSmall+1))
	if err != nil {
		return nil, o, objects.ErrAway
	}
	p, err := storepics.Render(data, smallPx)
	if err != nil {
		return nil, o, objects.ErrUnsupported
	}
	return io.NopCloser(bytes.NewReader(p.Data)), objects.Object{Key: name, Size: int64(len(p.Data)), Type: p.Type, Changed: o.Changed}, nil
}

func kind(in objects.BucketUploadStart) objects.Object {
	t := strings.TrimSpace(in.Type)
	if t == "" || len(t) > maxType || strings.ContainsFunc(t, func(r rune) bool { return r < ' ' || r > '~' }) {
		t = "application/octet-stream"
	}
	return objects.Object{Type: t}
}

// free says whether a file may be written. It is no condition of the write: a bucket that ever got one can move only to a
// storage that has conditions, and the panel must not decide that for the app.
func (s *service) free(ctx context.Context, bucket string, in objects.BucketUploadStart) error {
	if in.Over {
		return nil
	}
	_, err := s.c.Head(ctx, bucket, in.Name)
	switch {
	case err == nil:
		return objects.ErrExists
	case errors.Is(err, objects.ErrNotFound):
		return nil
	}
	return err
}

func (s *service) Put(ctx context.Context, bucket string, in objects.BucketUploadStart, data []byte) (objects.BucketFile, error) {
	if !isFile(in.Name) || in.Size != int64(len(data)) || len(data) > objects.MaxPart {
		return objects.BucketFile{}, objects.ErrInvalid
	}
	if err := s.free(ctx, bucket, in); err != nil {
		return objects.BucketFile{}, err
	}
	if _, err := s.c.Put(ctx, bucket, in.Name, bytes.NewReader(data), in.Size, kind(in), objects.Condition{}); err != nil {
		return objects.BucketFile{}, err
	}
	return objects.BucketFile{Name: in.Name, Size: in.Size, Changed: s.now().Unix()}, nil
}

func (s *service) Delete(ctx context.Context, bucket string, in objects.BucketDelete) (objects.BucketDeleted, error) {
	out := objects.BucketDeleted{Failed: []string{}}
	if err := check(in.BucketNames); err != nil {
		return out, err
	}
	if len(in.Folders) > 0 && !in.Large {
		n := 0
		for _, f := range in.Folders {
			err := s.walk(ctx, bucket, f, func(all []objects.Object) (bool, error) {
				n += len(all)
				return n <= objects.LargeFolder, nil
			})
			if err != nil {
				return out, err
			}
		}
		if n > objects.LargeFolder {
			return out, objects.ErrState
		}
	}
	remove := func(names []string) error {
		failed, err := s.c.Delete(ctx, bucket, names)
		if err != nil {
			return err
		}
		out.Files += int64(len(names) - len(failed))
		out.Failed = append(out.Failed, failed[:min(len(failed), page-min(len(out.Failed), page))]...)
		return nil
	}
	for names := range slices.Chunk(in.Files, page) {
		if err := remove(names); err != nil {
			return out, err
		}
	}
	for _, f := range in.Folders {
		err := s.walk(ctx, bucket, f, func(all []objects.Object) (bool, error) {
			names := []string{}
			for _, o := range all {
				if strings.HasPrefix(o.Key, f) && !hidden(o.Key) {
					names = append(names, o.Key)
				}
			}
			if len(names) == 0 {
				return true, nil
			}
			return true, remove(names)
		})
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

func (s *service) StartUpload(ctx context.Context, bucket string, in objects.BucketUploadStart) (objects.BucketUpload, error) {
	if !isFile(in.Name) || in.Size < 0 || in.Size > maxParts*objects.MaxPart {
		return objects.BucketUpload{}, objects.ErrInvalid
	}
	if err := s.free(ctx, bucket, in); err != nil {
		return objects.BucketUpload{}, err
	}
	s.drop(ctx)
	s.mu.Lock()
	full := len(s.ups) >= maxUploads
	s.mu.Unlock()
	if full {
		return objects.BucketUpload{}, objects.ErrSlow
	}
	u, err := s.c.Upload(ctx, bucket, in.Name, kind(in))
	if err != nil {
		return objects.BucketUpload{}, err
	}
	id, x := ids.New(uploadPrefix), &upload{in: in, u: u, used: s.now()}
	s.mu.Lock()
	s.ups[id] = x
	s.mu.Unlock()
	return x.shown(id), nil
}

func (u *upload) shown(id string) objects.BucketUpload {
	return objects.BucketUpload{ID: id, Name: u.in.Name, Size: u.in.Size, Part: objects.MaxPart, Done: u.done}
}

// drop ends uploads nobody goes on with.
func (s *service) drop(ctx context.Context) {
	s.mu.Lock()
	old := []*upload{}
	for id, x := range s.ups {
		if x.turn.TryLock() {
			if s.now().Sub(x.used).Abs() > uploadLife {
				old = append(old, x)
				delete(s.ups, id)
			}
			x.turn.Unlock()
		}
	}
	s.mu.Unlock()
	for _, x := range old {
		_ = s.c.Abort(ctx, x.u)
	}
}

// open gives an upload to one caller at a time.
func (s *service) open(bucket, id string) (*upload, error) {
	s.mu.Lock()
	x := s.ups[id]
	s.mu.Unlock()
	if x == nil || x.u.Bucket != bucket {
		return nil, objects.ErrNotFound
	}
	if !x.turn.TryLock() {
		return nil, objects.ErrSlow
	}
	return x, nil
}

func (s *service) Uploading(_ context.Context, bucket, id string) (objects.BucketUpload, error) {
	x, err := s.open(bucket, id)
	if err != nil {
		return objects.BucketUpload{}, err
	}
	defer x.turn.Unlock()
	return x.shown(id), nil
}

func (s *service) PutPart(ctx context.Context, bucket, id string, at int64, data []byte) (objects.BucketUpload, error) {
	x, err := s.open(bucket, id)
	if err != nil {
		return objects.BucketUpload{}, err
	}
	defer x.turn.Unlock()
	if at != x.done {
		return x.shown(id), objects.ErrChanged
	}
	if int64(len(data)) != min(objects.MaxPart, x.in.Size-x.done) || len(data) == 0 {
		return x.shown(id), objects.ErrInvalid
	}
	p, err := s.c.PutPart(ctx, x.u, len(x.parts)+1, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return x.shown(id), s.lost(id, err)
	}
	x.parts, x.done, x.used = append(x.parts, p), x.done+int64(len(data)), s.now()
	return x.shown(id), nil
}

// lost forgets an upload the storage no longer knows, as after a move.
func (s *service) lost(id string, err error) error {
	if errors.Is(err, objects.ErrNotFound) {
		s.forget(id)
	}
	return err
}

func (s *service) forget(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.ups, id)
}

func (s *service) FinishUpload(ctx context.Context, bucket, id string) (objects.BucketFile, error) {
	x, err := s.open(bucket, id)
	if err != nil {
		return objects.BucketFile{}, err
	}
	defer x.turn.Unlock()
	if x.done != x.in.Size {
		return objects.BucketFile{}, objects.ErrState
	}
	if err := s.free(ctx, bucket, x.in); err != nil {
		return objects.BucketFile{}, err
	}
	if x.in.Size == 0 {
		_, err = s.c.Put(ctx, bucket, x.in.Name, bytes.NewReader(nil), 0, kind(x.in), objects.Condition{})
		if err == nil {
			_ = s.c.Abort(ctx, x.u)
		}
	} else {
		_, err = s.c.Complete(ctx, x.u, x.parts, objects.Condition{})
	}
	if err != nil {
		return objects.BucketFile{}, s.lost(id, err)
	}
	s.forget(id)
	return objects.BucketFile{Name: x.in.Name, Size: x.in.Size, Changed: s.now().Unix()}, nil
}

func (s *service) StopUpload(ctx context.Context, bucket, id string) error {
	x, err := s.open(bucket, id)
	if err != nil {
		return err
	}
	defer x.turn.Unlock()
	if err := s.c.Abort(ctx, x.u); err != nil && !errors.Is(err, objects.ErrNotFound) {
		return err
	}
	s.forget(id)
	return nil
}
