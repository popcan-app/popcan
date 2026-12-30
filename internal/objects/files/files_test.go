package files

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
)

type rig struct {
	objects.FileService
	store *objectstest.Store
	world *objectstest.World
	gate  *objectstest.Gate
	now   time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	w := objectstest.NewWorld()
	r := &rig{world: w, store: w.Add(objects.Storage{ID: "sto_a"}, "real"), gate: objectstest.NewGate(w), now: time.Unix(1_800_000_000, 0)}
	w.Set(objects.Bucket{Name: "notes-files", At: objects.Side{Storage: "sto_a", Bucket: "real", Gen: 1}})
	r.FileService = New(Options{Gate: r.gate, Now: func() time.Time { return r.now }})
	return r
}

func (r *rig) fill(t *testing.T, names ...string) {
	t.Helper()
	for _, n := range names {
		if _, err := r.Put(t.Context(), "notes-files", objects.BucketUploadStart{Name: n, Size: 1}, []byte("x")); err != nil {
			t.Fatal(n, err)
		}
	}
}

func TestFoldersAndNames(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.fill(t, "a.txt", "b.txt", "photos/1.jpg", "photos/2.jpg", "photos/old/3.jpg", "photos-private/4.jpg")
	for _, n := range []string{"photos/", objects.Mark + "mov_1"} {
		if _, err := r.store.Put(t.Context(), "real", n, strings.NewReader(""), 0, objects.Object{}, objects.Condition{}); err != nil {
			t.Fatal(err)
		}
	}
	for want, in := range map[string]objects.BucketFilesAsk{
		"[photos-private/ photos/] [a.txt b.txt]":   {Most: 100},
		"[photos/old/] [photos/1.jpg photos/2.jpg]": {Folder: "photos/", Most: 100},
		"[] [photos/2.jpg]":                         {Folder: "photos/", Begins: "2", Most: 100},
		"[photos-private/ photos/] []":              {Begins: "ph", Most: 100},
		"[] []":                                     {Folder: "nothing/", Most: 100},
	} {
		got, err := r.Files(t.Context(), "notes-files", in)
		names := []string{}
		for _, f := range got.Files {
			names = append(names, f.Name)
		}
		if s := fmt.Sprint(got.Folders, names); err != nil || s != want {
			t.Errorf("%+v: %s %v", in, s, err)
		}
	}
	seen, next := 0, ""
	for {
		p, err := r.Files(t.Context(), "notes-files", objects.BucketFilesAsk{Most: 1, Next: next})
		if err != nil {
			t.Fatal(err)
		}
		seen += len(p.Files) + len(p.Folders)
		if next = p.Next; next == "" {
			break
		}
	}
	if seen != 4 {
		t.Fatal(seen)
	}
	c, err := r.Count(t.Context(), "notes-files", objects.BucketNames{Files: []string{"a.txt", "a.txt", "none", "photos/1.jpg"}, Folders: []string{"photos/", "photos/old/"}})
	if err != nil || c.Files != 5 || c.Bytes != 4 || c.More {
		t.Fatal(c, err)
	}
	d, err := r.Delete(t.Context(), "notes-files", objects.BucketDelete{BucketNames: objects.BucketNames{Files: []string{"a.txt"}, Folders: []string{"photos/"}}})
	if left := r.store.Files("real"); err != nil || d.Files != 5 || len(d.Failed) != 0 || len(left) != 3 || left["photos-private/4.jpg"] == "" {
		t.Fatal(d, err, left)
	}
}

func TestNamesThatAreNone(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	for _, n := range []string{"", "/a", "a//b", "../a", "a/./b", "a/..", "a\x00", "a\nb", "\xff", "folder/", strings.Repeat("a", 1025), objects.Mark + "mov_1"} {
		if _, err := r.Put(t.Context(), "notes-files", objects.BucketUploadStart{Name: n, Size: 1}, []byte("x")); !errors.Is(err, objects.ErrInvalid) {
			t.Errorf("%q: %v", n, err)
		}
		if _, _, err := r.Open(t.Context(), "notes-files", n, false); !errors.Is(err, objects.ErrInvalid) {
			t.Errorf("%q: %v", n, err)
		}
	}
	for _, f := range []string{"a", "../", "/", "a//"} {
		if _, err := r.Delete(t.Context(), "notes-files", objects.BucketDelete{BucketNames: objects.BucketNames{Folders: []string{f}}}); !errors.Is(err, objects.ErrInvalid) {
			t.Errorf("%q: %v", f, err)
		}
	}
	if _, err := r.Files(t.Context(), "none", objects.BucketFilesAsk{}); !errors.Is(err, objects.ErrNotFound) {
		t.Error(err)
	}
}

func TestAnUploadGoesOnAfterACut(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	data := bytes.Repeat([]byte("0123456789abcdef"), objects.MaxPart/16)
	data = append(append([]byte{}, data...), "the end"...)
	in := objects.BucketUploadStart{Name: "film.mp4", Size: int64(len(data)), Type: "video/mp4"}
	u, err := r.StartUpload(t.Context(), "notes-files", in)
	if err != nil || u.Part != objects.MaxPart || u.Done != 0 {
		t.Fatal(u, err)
	}
	r.store.Fault(func(f *objectstest.Faults) { f.Silent = true })
	if _, err := r.PutPart(t.Context(), "notes-files", u.ID, 0, data[:objects.MaxPart]); err == nil {
		t.Fatal("a part that did not arrive")
	}
	r.store.Fault(func(f *objectstest.Faults) { f.Silent = false })
	if u, err = r.Uploading(t.Context(), "notes-files", u.ID); err != nil || u.Done != 0 {
		t.Fatal(u, err)
	}
	if u, err = r.PutPart(t.Context(), "notes-files", u.ID, 0, data[:objects.MaxPart]); err != nil || u.Done != objects.MaxPart {
		t.Fatal(u, err)
	}
	if _, err = r.PutPart(t.Context(), "notes-files", u.ID, 0, data[:objects.MaxPart]); !errors.Is(err, objects.ErrChanged) {
		t.Fatal(err)
	}
	if _, err = r.PutPart(t.Context(), "notes-files", u.ID, objects.MaxPart, []byte("more than is left")); !errors.Is(err, objects.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err = r.FinishUpload(t.Context(), "notes-files", u.ID); !errors.Is(err, objects.ErrState) {
		t.Fatal(err)
	}
	if _, err = r.PutPart(t.Context(), "other", u.ID, objects.MaxPart, data[objects.MaxPart:]); !errors.Is(err, objects.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err = r.PutPart(t.Context(), "notes-files", u.ID, objects.MaxPart, data[objects.MaxPart:]); err != nil {
		t.Fatal(err)
	}
	if f, err := r.FinishUpload(t.Context(), "notes-files", u.ID); err != nil || f.Size != in.Size || r.store.Files("real")["film.mp4"] != string(data) {
		t.Fatal(f, err)
	}
	if _, err = r.StartUpload(t.Context(), "notes-files", in); !errors.Is(err, objects.ErrExists) {
		t.Fatal(err)
	}
	// Nothing of it was a condition: such a bucket could no longer move everywhere.
	if b, _ := r.world.Bucket("notes-files"); b.Asked {
		t.Fatal("the panel asked for a condition")
	}
	in.Over = true
	if u, err = r.StartUpload(t.Context(), "notes-files", in); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(25 * time.Hour)
	in.Size = 0
	n, err := r.StartUpload(t.Context(), "notes-files", in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Uploading(t.Context(), "notes-files", u.ID); !errors.Is(err, objects.ErrNotFound) {
		t.Fatal("an upload nobody goes on with stays", err)
	}
	if _, err := r.FinishUpload(t.Context(), "notes-files", n.ID); err != nil || r.store.Files("real")["film.mp4"] != "" {
		t.Fatal(err)
	}
	n, err = r.StartUpload(t.Context(), "notes-files", in)
	if err = errors.Join(err, r.StopUpload(t.Context(), "notes-files", n.ID)); err != nil {
		t.Fatal(err)
	}
	if all, err := r.store.Uploads(t.Context(), "real"); err != nil || len(all) != 0 {
		t.Fatal(all, err)
	}
}

func TestAFullOrClosedBucket(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.fill(t, "a")
	b, _ := r.world.Bucket("notes-files")
	b.Full = true
	r.world.Set(b)
	if _, err := r.Put(t.Context(), "notes-files", objects.BucketUploadStart{Name: "b", Size: 1}, []byte("x")); !errors.Is(err, objects.ErrFull) {
		t.Fatal(err)
	}
	b.Closed = objects.ClosedGone
	r.world.Set(b)
	if _, err := r.Files(t.Context(), "notes-files", objects.BucketFilesAsk{}); !errors.Is(err, objects.ErrClosed) {
		t.Fatal(err)
	}
}

func TestLittlePictures(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 900, 300))); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"a.png": b.Bytes(), "evil.png": []byte("<svg onload=alert(1)>"), "half.png": b.Bytes()[:60]} {
		if _, err := r.Put(t.Context(), "notes-files", objects.BucketUploadStart{Name: name, Size: int64(len(data)), Type: "image/png"}, data); err != nil {
			t.Fatal(err)
		}
	}
	f, o, err := r.Open(t.Context(), "notes-files", "a.png", true)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width != smallPx || !strings.HasPrefix(o.Type, "image/") {
		t.Fatal(cfg, o, err)
	}
	for _, n := range []string{"evil.png", "half.png"} {
		if _, _, err := r.Open(t.Context(), "notes-files", n, true); !errors.Is(err, objects.ErrUnsupported) {
			t.Error(n, err)
		}
	}
	f, o, err = r.Open(t.Context(), "notes-files", "a.png", false)
	if err != nil {
		t.Fatal(err)
	}
	if all, _ := io.ReadAll(f); len(all) != b.Len() || o.Size != int64(b.Len()) {
		t.Fatal("not the whole file")
	}
}
