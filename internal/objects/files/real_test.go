package files

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

// straight is a gate that hands everything on.
type straight struct {
	objects.Gate
	objects.Client
}

func (s straight) Inside() objects.Client { return s.Client }

func TestFilesInARealStorage(t *testing.T) {
	t.Parallel()
	bin, err := exec.LookPath("versitygw")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("versitygw is not installed")
		}
		t.Skip("versitygw is not installed")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	at := "127.0.0.1:" + strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	_ = l.Close()
	c := s3.New(s3.Options{Address: "http://" + at, Region: objects.Region, Key: "someone", Secret: objects.NewSecret("a-secret"), Dial: func(ctx context.Context) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", at)
	}})
	if _, err := c.Buckets(t.Context()); errors.Is(err, objects.ErrNotBuilt) {
		t.Skip("there is no client yet")
	}
	p := exec.CommandContext(t.Context(), bin, "--quiet", "--port", at, "--region", objects.Region, "posix", t.TempDir())
	p.Env = append(os.Environ(), "ROOT_ACCESS_KEY=someone", "ROOT_SECRET_KEY=a-secret")
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Process.Kill(); _ = p.Wait() })
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if err = c.MakeBucket(t.Context(), "notes-files"); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal(err)
		}
	}
	f := New(Options{Gate: straight{Client: c}})
	for _, name := range []string{"a/one.txt", "a/b/two ü+%.txt", "top.txt"} {
		if _, err := f.Put(t.Context(), "notes-files", objects.BucketUploadStart{Name: name, Size: 1, Type: "text/plain"}, []byte("x")); err != nil {
			t.Fatal(name, err)
		}
	}
	list, err := f.Files(t.Context(), "notes-files", objects.BucketFilesAsk{})
	if err != nil || len(list.Folders) != 1 || len(list.Files) != 1 || list.Files[0].Name != "top.txt" {
		t.Fatalf("%+v %v", list, err)
	}
	data := append(bytes.Repeat([]byte("0123456789abcdef"), objects.MaxPart/16), "the end"...)
	in := objects.BucketUploadStart{Name: "a/film.mp4", Size: int64(len(data)), Type: "video/mp4"}
	u, err := f.StartUpload(t.Context(), "notes-files", in)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range [][]byte{data[:objects.MaxPart], data[objects.MaxPart:]} {
		if u, err = f.PutPart(t.Context(), "notes-files", u.ID, u.Done, part); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.FinishUpload(t.Context(), "notes-files", u.ID); err != nil {
		t.Fatal(err)
	}
	r, o, err := f.Open(t.Context(), "notes-files", "a/film.mp4", false)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(r)
	if err := errors.Join(err, r.Close()); err != nil || !bytes.Equal(got, data) || o.Type != "video/mp4" {
		t.Fatal(o, err)
	}
	if _, err := f.Delete(t.Context(), "notes-files", objects.BucketDelete{Folders: []string{"a/"}}); err != nil {
		t.Fatal(err)
	}
	page, err := c.List(t.Context(), "notes-files", "", "", "", 100)
	if err != nil || len(page.Objects) != 1 || page.Objects[0].Key != "top.txt" {
		t.Fatalf("%+v %v", page, err)
	}
}
