package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/care"
	"github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var _ run.Buckets = (*boxes)(nil)

func (b *boxes) bucket(at run.BucketAt) string {
	return filepath.Join(b.dir, at.App, filepath.Base(at.Folder))
}

func (b *boxes) aside(at run.BucketAt, job string) string {
	return filepath.Join(b.dir, "beside", at.Name+"."+job)
}

func clone(ctx context.Context, from, to string) error {
	if err := errors.Join(os.RemoveAll(to), os.MkdirAll(filepath.Dir(to), 0o700)); err != nil {
		return err
	}
	return exec.CommandContext(ctx, "cp", "-a", from, to).Run()
}

func (b *boxes) SaveBucket(ctx context.Context, at run.BucketAt, _ run.Vault, _ func(devices.Fetched)) (run.Saved, error) {
	id := ids.New("snap_")
	return run.Saved{Snapshot: id, Size: 1}, clone(ctx, b.bucket(at), filepath.Join(b.dir, "kept", id))
}

func (b *boxes) BringBucket(ctx context.Context, at run.BucketAt, job string, v run.Vault, _ func(devices.Fetched)) error {
	return clone(ctx, filepath.Join(b.dir, "kept", v.Snapshot), b.aside(at, job))
}

func (b *boxes) SwapBucket(_ context.Context, at run.BucketAt, job string, _ bool) error {
	is, other := b.bucket(at), b.aside(at, job)
	if err := os.Rename(is, other+".was"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(other, is)
}

func (b *boxes) DropBucket(_ context.Context, at run.BucketAt, job string) error {
	if job == "" {
		job = "*"
	}
	all, err := filepath.Glob(b.aside(at, job))
	was, err2 := filepath.Glob(b.aside(at, job) + ".was")
	for _, p := range append(all, was...) {
		err = errors.Join(err, os.RemoveAll(p))
	}
	return errors.Join(err, err2)
}

// TestTheFilesOfAnAppComeBackWithIt goes the whole way with versitygw. Only the engine and the backups are made up: they
// copy the folder of the bucket.
func TestTheFilesOfAnAppComeBackWithIt(t *testing.T) {
	t.Parallel()
	copier := &serverappstest.Copier{}
	r := newStoring(t, copier)
	bucket, kept := r.env["BUCKET"], r.door.a.objects.care
	read := func() (string, objects.Object, error) {
		body, o, err := r.client("notes").Get(t.Context(), bucket, "a.png", objects.Range{})
		if err != nil {
			return "", o, err
		}
		defer body.Close()
		raw, err := io.ReadAll(body)
		return string(raw), o, err
	}
	put := func(text string) {
		t.Helper()
		if err := r.put(t.Context(), "notes", bucket, "a.png", text); err != nil {
			t.Fatal(err)
		}
	}
	is := func(text string) {
		t.Helper()
		if got, o, err := read(); err != nil || got != text || o.Type != "image/png" {
			t.Fatalf("%q %+v %v, want %q", got, o, err, text)
		}
	}
	backup := func() (objects.BucketBackup, objects.Warning) {
		t.Helper()
		var d objects.BucketDetail
		r.call(http.MethodGet, "/buckets/"+bucket, nil, http.StatusOK, &d)
		return d.Backup, d.Warning
	}
	if x, warning := backup(); x.Last != 0 || !x.On || warning != objects.NoBackup {
		t.Fatalf("%+v %q", x, warning)
	}

	put("then")
	var j serverapps.ServerJob
	r.call(http.MethodPost, "/server-apps/notes/copies", nil, http.StatusOK, &j)
	r.ended(j)
	if err := kept.SaveBuckets(t.Context(), "notes", serverapps.CopyByHand, nil); err != nil {
		t.Fatal(err)
	}
	if x, warning := backup(); x.Last == 0 || warning != objects.SameDisk {
		t.Fatalf("%+v %q", x, warning)
	}
	put("now")
	var c serverapps.ServerAppCopies
	r.call(http.MethodGet, "/server-apps/notes/copies", nil, http.StatusOK, &c)
	if c.Files == nil || c.Files.Own != 1 || len(c.Copies) != 1 || c.Files.Made[c.Copies[0].ID] == 0 {
		t.Fatalf("%+v %+v", c, c.Files)
	}
	first := c.Copies[0].ID
	restore := func(files bool) {
		t.Helper()
		r.call(http.MethodPost, "/server-apps/notes/restore", serverapps.ServerAppRestore{Copy: first, Files: files}, http.StatusOK, &j)
		r.ended(j)
	}
	restore(false)
	is("now")
	restore(true)
	is("then")

	b, _ := r.door.a.objects.desk.Bucket(bucket)
	if err := os.RemoveAll(filepath.Join(r.box.dir, own.App(r.card.ID), b.At.Bucket)); err != nil {
		t.Fatal(err)
	}
	restore(false)
	is("then")
	put("after")
	is("after")
	if left, err := os.ReadDir(filepath.Join(r.box.dir, "beside")); err != nil || len(left) != 0 {
		t.Fatalf("%v %v", left, err)
	}

	r.call(http.MethodDelete, "/server-apps/notes?data=true", nil, http.StatusOK, &j)
	r.ended(j)
	if x, err := copier.List(t.Context(), spec.BucketOf(bucket)); err != nil || len(x.Copies) != 0 {
		t.Fatalf("the backups outlive the files: %+v %v", x, err)
	}
}

func TestTheFilesOfAnAppFollowItsPlan(t *testing.T) {
	t.Parallel()
	r := newStoring(t, &serverappstest.Copier{})
	a, name := r.door.a, spec.BucketOf(r.env["BUCKET"])
	if w := a.appWish(t.Context(), name); w.With != "notes" {
		t.Fatalf("%+v", w)
	}
	if w := a.appWish(t.Context(), spec.BucketOf("nobody-files")); w.With != "" {
		t.Fatalf("%+v", w)
	}
	all, err := a.keptThings(t.Context())
	if err != nil || len(all) != 2 || !strings.Contains(all["app:"+name].Name, r.env["BUCKET"]) {
		t.Fatalf("%+v %v", all, err)
	}
	if copiedName(name) != "the files of an app" {
		t.Fatal(copiedName(name))
	}
}

func TestTheChoiceOfAStorageSaysWhatThePlanLacks(t *testing.T) {
	t.Parallel()
	r := newStoring(t, &serverappstest.Copier{})
	for file, want := range map[string]objects.Warning{
		storingFile: objects.SameDisk,
		strings.Replace(storingFile, "  version: 1\n", "  version: 1\n  copies: {when: off}\n", 1): objects.NoBackup,
	} {
		var c serverapps.ServerAppCheck
		r.call(http.MethodPut, "/server-apps/other/draft", serverapps.ServerAppFiles{Compose: strings.Replace(file, "name: notes", "name: other", 1)}, http.StatusOK, &c)
		if c.Storage == nil || len(c.Storage.Offers) != 1 || c.Storage.Offers[0].Warning != want {
			t.Fatalf("%+v %+v, want %q", c, c.Storage, want)
		}
	}
}

func TestTheOwnerHearsAboutAStorageOnce(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	open := func(key string) int {
		t.Helper()
		n := 0
		if err := d.a.Store.DB.QueryRowContext(t.Context(), "SELECT count(*) FROM inbox_items WHERE sender_key = ? AND done_at = 0", key).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, kind := range []care.NoticeKind{care.NoticeLow, care.NoticeFull, care.NoticeAway, care.NoticeGone, care.NoticeOld} {
		n := care.Notice{Kind: kind, Key: "sto_a", Name: "Home", Apps: []string{"Notes"}, Free: 1_500_000_000, Bytes: 2_000_000}
		title, body := storageWords(n)
		if !strings.Contains(title, "“Home”") || body == "" {
			t.Errorf("%q %q", title, body)
		}
		key := "storage:" + string(kind) + ":sto_a"
		d.a.tellStorage(t.Context(), n)
		d.a.tellStorage(t.Context(), n)
		if got := open(key); got != 1 {
			t.Errorf("%s is told %d times", kind, got)
		}
		n.Over = true
		d.a.tellStorage(t.Context(), n)
		if got := open(key); got != 0 {
			t.Errorf("%s stays", kind)
		}
	}
	if s := roughly(1_500_000_000); s != "1.5 GB" {
		t.Error(s)
	}
	if s := roughly(2_000_000); s != "2 MB" {
		t.Error(s)
	}
}
