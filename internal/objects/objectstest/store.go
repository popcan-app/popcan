package objectstest

import (
	"bytes"
	"cmp"
	"context"
	"crypto/md5"
	"encoding/hex"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
)

// Faults are what a storage does wrong. They can be changed at any time with Store.Fault.
type Faults struct {
	// Silent answers nothing: reads fail with ErrAway, writes with ErrUnclear and do nothing.
	Silent bool
	// Late answers a write with ErrUnclear and does it when Settle is called.
	Late bool
	// OldList shows lists as they were when it was set.
	OldList bool
	// Foreign gives fingerprints that are no MD5.
	Foreign bool
	// Slow holds Complete until the channel is closed or ctx ends; the file is there all the same.
	Slow <-chan struct{}
	// NoConditions refuses conditions with ErrUnsupported.
	NoConditions bool
	// Full refuses writes with ErrFull.
	Full bool
}

type stored struct {
	objects.Object
	data []byte
}

type upload struct {
	objects.Upload
	o     objects.Object
	parts map[int][]byte
}

// Store is one storage.
type Store struct {
	Now func() time.Time

	mu      sync.Mutex
	faults  Faults
	buckets map[string]map[string]stored
	old     map[string]map[string]stored
	uploads map[string]*upload
	late    []func()
	next    int
	keeps   objects.Keeps
}

var _ objects.Client = (*Store)(nil)

func NewStore(buckets ...string) *Store {
	s := &Store{Now: time.Now, buckets: map[string]map[string]stored{}, uploads: map[string]*upload{}}
	for _, b := range buckets {
		s.buckets[b] = map[string]stored{}
	}
	return s
}

func copied(all map[string]map[string]stored) map[string]map[string]stored {
	out := map[string]map[string]stored{}
	for name, files := range all {
		out[name] = maps.Clone(files)
	}
	return out
}

func (s *Store) Fault(change func(f *Faults)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.faults.OldList
	change(&s.faults)
	if s.faults.OldList && !was {
		s.old = copied(s.buckets)
	}
}

// Settle does the writes that were late, in their order.
func (s *Store) Settle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, do := range s.late {
		do()
	}
	s.late = nil
}

// Files are the contents of a bucket by name.
func (s *Store) Files(bucket string) map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	for name, f := range s.buckets[bucket] {
		out[name] = string(f.data)
	}
	return out
}

func (s *Store) SetKeeps(k objects.Keeps) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keeps = k
}

func (s *Store) print(data []byte) string {
	sum := md5.Sum(data)
	if s.faults.Foreign {
		s.next++
		return "f-" + strconv.Itoa(s.next)
	}
	return hex.EncodeToString(sum[:])
}

func (s *Store) open(ctx context.Context, bucket string) (map[string]stored, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.faults.Silent {
		return nil, objects.ErrAway
	}
	files, ok := s.buckets[bucket]
	if !ok {
		return nil, objects.ErrNotFound
	}
	return files, nil
}

// write does a change now, never or later. mu is held.
func (s *Store) write(ctx context.Context, do func()) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case s.faults.Silent:
		return objects.ErrUnclear
	case s.faults.Late:
		s.late = append(s.late, do)
		return objects.ErrUnclear
	}
	do()
	return nil
}

func (s *Store) List(ctx context.Context, bucket, prefix, delimiter, next string, most int) (objects.Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	files, err := s.open(ctx, bucket)
	if err != nil {
		return objects.Page{}, err
	}
	if s.faults.OldList {
		files = s.old[bucket]
	}
	most = cmp.Or(max(most, 0), 1000)
	out := objects.Page{}
	last := ""
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		folder := ""
		if at := strings.Index(name[len(prefix):], delimiter); delimiter != "" && at >= 0 {
			folder = name[:len(prefix)+at+len(delimiter)]
		}
		entry := cmp.Or(folder, name)
		if entry <= next || folder != "" && folder == last {
			continue
		}
		if len(out.Objects)+len(out.Folders) == most {
			out.Next = last
			return out, nil
		}
		last = entry
		if folder != "" {
			out.Folders = append(out.Folders, folder)
			continue
		}
		f := files[name]
		out.Objects = append(out.Objects, objects.Object{Key: name, Size: f.Size, ETag: f.ETag, Changed: f.Changed})
	}
	return out, nil
}

func (s *Store) Head(ctx context.Context, bucket, key string) (objects.Object, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	files, err := s.open(ctx, bucket)
	if err != nil {
		return objects.Object{}, err
	}
	f, ok := files[key]
	if !ok {
		return objects.Object{}, objects.ErrNotFound
	}
	o := f.Object
	o.Tags = nil
	return o, nil
}

func (s *Store) Get(ctx context.Context, bucket, key string, r objects.Range) (io.ReadCloser, objects.Object, error) {
	o, err := s.Head(ctx, bucket, key)
	if err != nil {
		return nil, o, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := part(s.buckets[bucket][key].data, r)
	if err != nil {
		return nil, o, err
	}
	return io.NopCloser(bytes.NewReader(data)), o, nil
}

func part(data []byte, r objects.Range) ([]byte, error) {
	size := int64(len(data))
	if r == (objects.Range{}) {
		return data, nil
	}
	if r.From < 0 || r.Length < 0 || r.From >= size {
		return nil, objects.ErrInvalid
	}
	if r.Length == 0 {
		return data[r.From:], nil
	}
	return data[r.From:min(size, r.From+r.Length)], nil
}

func exact(body io.Reader, size int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, size+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != size {
		return nil, objects.ErrInvalid
	}
	return data, nil
}

func (s *Store) holds(files map[string]stored, key string, c objects.Condition) error {
	if c == (objects.Condition{}) {
		return nil
	}
	f, there := files[key]
	switch {
	case s.faults.NoConditions:
		return objects.ErrUnsupported
	case c.IfNone && there, c.IfMatch != "" && (!there || f.ETag != c.IfMatch):
		return objects.ErrCondition
	}
	return nil
}

func (s *Store) keep(files map[string]stored, key string, data []byte, o objects.Object, tag string) func() {
	o.Key, o.Size, o.ETag, o.Changed = key, int64(len(data)), tag, s.Now()
	return func() { files[key] = stored{o, data} }
}

func (s *Store) Put(ctx context.Context, bucket, key string, body io.Reader, size int64, o objects.Object, c objects.Condition) (string, error) {
	data, err := exact(body, size)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	files, err := s.open(ctx, bucket)
	if err != nil {
		if s.faults.Silent {
			err = objects.ErrUnclear
		}
		return "", err
	}
	if s.faults.Full {
		return "", objects.ErrFull
	}
	if err := s.holds(files, key, c); err != nil {
		return "", err
	}
	tag := s.print(data)
	if err := s.write(ctx, s.keep(files, key, data, o, tag)); err != nil {
		return "", err
	}
	return tag, nil
}

func (s *Store) Delete(ctx context.Context, bucket string, keys []string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	files, ok := s.buckets[bucket]
	if !ok {
		return keys, objects.ErrNotFound
	}
	err := s.write(ctx, func() {
		for _, k := range keys {
			delete(files, k)
		}
	})
	if err != nil {
		return keys, err
	}
	return nil, nil
}

func (s *Store) Tags(ctx context.Context, bucket, key string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	files, err := s.open(ctx, bucket)
	if err != nil {
		return nil, err
	}
	f, ok := files[key]
	if !ok {
		return nil, objects.ErrNotFound
	}
	return maps.Clone(f.Tags), nil
}

func (s *Store) Upload(ctx context.Context, bucket, key string, o objects.Object) (objects.Upload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.open(ctx, bucket); err != nil {
		return objects.Upload{}, err
	}
	s.next++
	u := objects.Upload{Bucket: bucket, Key: key, ID: "u" + strconv.Itoa(s.next), Began: s.Now()}
	s.uploads[u.ID] = &upload{u, o, map[int][]byte{}}
	return u, nil
}

func (s *Store) Uploads(ctx context.Context, bucket string) ([]objects.Upload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.open(ctx, bucket); err != nil {
		return nil, err
	}
	out := []objects.Upload{}
	for _, id := range slices.Sorted(maps.Keys(s.uploads)) {
		if u := s.uploads[id]; u.Bucket == bucket {
			out = append(out, u.Upload)
		}
	}
	return out, nil
}

func (s *Store) upload(ctx context.Context, u objects.Upload) (*upload, error) {
	if _, err := s.open(ctx, u.Bucket); err != nil {
		return nil, err
	}
	x := s.uploads[u.ID]
	if x == nil || x.Bucket != u.Bucket || x.Key != u.Key {
		return nil, objects.ErrNotFound
	}
	return x, nil
}

func (s *Store) PutPart(ctx context.Context, u objects.Upload, number int, body io.Reader, size int64) (objects.Part, error) {
	data, err := exact(body, size)
	if err != nil {
		return objects.Part{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addPart(ctx, u, number, data)
}

func (s *Store) addPart(ctx context.Context, u objects.Upload, number int, data []byte) (objects.Part, error) {
	x, err := s.upload(ctx, u)
	if err != nil {
		return objects.Part{}, err
	}
	if s.faults.Full {
		return objects.Part{}, objects.ErrFull
	}
	if err := s.write(ctx, func() { x.parts[number] = data }); err != nil {
		return objects.Part{}, err
	}
	return partOf(number, data), nil
}

func partOf(number int, data []byte) objects.Part {
	sum := md5.Sum(data)
	return objects.Part{Number: number, Size: int64(len(data)), ETag: hex.EncodeToString(sum[:])}
}

func (s *Store) CopyPart(ctx context.Context, u objects.Upload, number int, bucket, key string, r objects.Range) (objects.Part, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	files, err := s.open(ctx, bucket)
	if err != nil {
		return objects.Part{}, err
	}
	f, ok := files[key]
	if !ok {
		return objects.Part{}, objects.ErrNotFound
	}
	data, err := part(f.data, r)
	if err != nil {
		return objects.Part{}, err
	}
	return s.addPart(ctx, u, number, data)
}

func (s *Store) Parts(ctx context.Context, u objects.Upload) ([]objects.Part, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, err := s.upload(ctx, u)
	if err != nil {
		return nil, err
	}
	out := []objects.Part{}
	for _, n := range slices.Sorted(maps.Keys(x.parts)) {
		out = append(out, partOf(n, x.parts[n]))
	}
	return out, nil
}

func (s *Store) Complete(ctx context.Context, u objects.Upload, parts []objects.Part, c objects.Condition) (string, error) {
	tag, slow, err := s.complete(ctx, u, parts, c)
	if err != nil || slow == nil {
		return tag, err
	}
	select {
	case <-slow:
		return tag, nil
	case <-ctx.Done():
		return "", objects.ErrUnclear
	}
}

func (s *Store) complete(ctx context.Context, u objects.Upload, parts []objects.Part, c objects.Condition) (string, <-chan struct{}, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, err := s.upload(ctx, u)
	if err != nil {
		return "", nil, err
	}
	files := s.buckets[u.Bucket]
	if err := s.holds(files, u.Key, c); err != nil {
		return "", nil, err
	}
	data, sums, last := []byte{}, []byte{}, 0
	for _, p := range parts {
		got, ok := x.parts[p.Number]
		sum := md5.Sum(got)
		if !ok || p.Number <= last || p.ETag != hex.EncodeToString(sum[:]) {
			return "", nil, objects.ErrInvalid
		}
		data, sums, last = append(data, got...), append(sums, sum[:]...), p.Number
	}
	if last == 0 {
		return "", nil, objects.ErrInvalid
	}
	tag := s.print(sums)
	if !s.faults.Foreign {
		tag += "-" + strconv.Itoa(len(parts))
	}
	put := s.keep(files, u.Key, data, x.o, tag)
	if err := s.write(ctx, func() { put(); delete(s.uploads, u.ID) }); err != nil {
		return "", nil, err
	}
	return tag, s.faults.Slow, nil
}

func (s *Store) Abort(ctx context.Context, u objects.Upload) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.upload(ctx, u); err != nil {
		return err
	}
	return s.write(ctx, func() { delete(s.uploads, u.ID) })
}

func (s *Store) MakeBucket(ctx context.Context, bucket string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.buckets[bucket] != nil {
		return objects.ErrExists
	}
	return s.write(ctx, func() { s.buckets[bucket] = map[string]stored{} })
}

func (s *Store) RemoveBucket(ctx context.Context, bucket string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	files, err := s.open(ctx, bucket)
	if err != nil {
		return err
	}
	if len(files) > 0 {
		return objects.ErrInUse
	}
	return s.write(ctx, func() { delete(s.buckets, bucket) })
}

func (s *Store) Buckets(ctx context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.faults.Silent {
		return nil, objects.ErrAway
	}
	return slices.Sorted(maps.Keys(s.buckets)), ctx.Err()
}

func (s *Store) Keeps(ctx context.Context, bucket string) (objects.Keeps, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.open(ctx, bucket)
	return s.keeps, err
}

func (s *Store) Clock() time.Time { return s.Now() }
