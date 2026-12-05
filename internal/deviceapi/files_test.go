package deviceapi_test

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestCleanPath(t *testing.T) {
	tests := []struct {
		in, want string
		ok       bool
	}{
		{"/", "/", true},
		{"/Download", "/Download", true},
		{"/Download/", "/Download", true},
		{"/DCIM/Camera/IMG 1.jpg", "/DCIM/Camera/IMG 1.jpg", true},
		{"/Документы/отчёт.pdf", "/Документы/отчёт.pdf", true},
		{"/Android", "/Android", true},
		{"/Android/media", "/Android/media", true},
		{"", "", false},
		{"Download", "", false},
		{"//", "", false},
		{"/a//b", "", false},
		{"/..", "", false},
		{"/Download/../Android/data", "", false},
		{"/./a", "", false},
		{"/a\\b", "", false},
		{"/a\x00b", "", false},
		{"/a\nb", "", false},
		{"/a\u202eb", "", false},
		{"/\xff", "", false},
		{"/Android/data", "", false},
		{"/android/DATA/com.example", "", false},
		{"/Android/obb/x", "", false},
		{"/" + strings.Repeat("a", 256), "", false},
		{"/" + strings.Repeat("a/", 2100), "", false},
	}
	for _, tt := range tests {
		got, err := deviceapi.CleanPath(tt.in)
		if (err == nil) != tt.ok || got != tt.want {
			t.Errorf("CleanPath(%q) = %q, %v", tt.in, got, err)
		}
	}
	if p, err := deviceapi.JoinPath("/", "a.txt"); err != nil || p != "/a.txt" {
		t.Fatal(p, err)
	}
	if _, err := deviceapi.JoinPath("/Download", "../x"); err == nil {
		t.Fatal("join accepted a slash")
	}
	if _, err := deviceapi.JoinPath("/Android", "data"); err == nil {
		t.Fatal("join reached Android/data")
	}
	if d, n := deviceapi.SplitPath("/a/b.txt"); d != "/a" || n != "b.txt" {
		t.Fatal(d, n)
	}
	if d, n := deviceapi.SplitPath("/b.txt"); d != "/" || n != "b.txt" {
		t.Fatal(d, n)
	}
}

func client(t *testing.T, srv *deviceapitest.Server) *deviceapi.Client {
	t.Helper()
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestFileMethods(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	c := client(t, srv)
	ctx := t.Context()
	l, err := c.Files(ctx, "/", 0, 0)
	if err != nil || l.Total < 4 || l.Entries[0].Name != "Android" || l.Entries[0].Type != "dir" {
		t.Fatalf("%+v %v", l, err)
	}
	a, err := c.Files(ctx, "/Android", 0, 0)
	if err != nil || len(a.Entries) != 0 || a.Skipped != 2 {
		t.Fatalf("Android/data and obb must be hidden: %+v %v", a, err)
	}
	if created, err := c.Mkdir(ctx, "/Download/new/deep"); err != nil || !created {
		t.Fatal(created, err)
	}
	if created, err := c.Mkdir(ctx, "/Download/new/deep"); err != nil || created {
		t.Fatal(created, err)
	}
	if err := c.MoveFile(ctx, "/Download/notes.txt", "/Documents/notes.txt", false); err != nil {
		t.Fatal(err)
	}
	info, err := c.StatFile(ctx, "/Documents/notes.txt")
	if err != nil || info.Type != "file" || info.Size == 0 {
		t.Fatalf("%+v %v", info, err)
	}
	if _, err := c.StatFile(ctx, "/Download/notes.txt"); deviceapi.Code(err) != "not_found" {
		t.Fatal(err)
	}
	if _, err := c.DeleteFile(ctx, "/Download", false); deviceapi.Code(err) != "conflict" {
		t.Fatal(err)
	}
	if n, err := c.DeleteFile(ctx, "/Download", true); err != nil || n < 2 {
		t.Fatal(n, err)
	}
	for _, bad := range []error{
		func() error { _, err := c.Files(ctx, "/../etc", 0, 0); return err }(),
		func() error { _, err := c.Files(ctx, "/", 0, 5000); return err }(),
		func() error { _, err := c.Mkdir(ctx, "/"); return err }(),
		func() error { _, err := c.DeleteFile(ctx, "/", true); return err }(),
		func() error { _, err := c.StatFile(ctx, "/Android/data/x"); return err }(),
		c.MoveFile(ctx, "/Documents", "/Documents/inside", false),
		c.MoveFile(ctx, "/Documents", "/Android/obb/x", false),
	} {
		if !errors.Is(bad, deviceapi.ErrInvalid) {
			t.Errorf("want ErrInvalid, got %v", bad)
		}
	}
}

func TestHostileListing(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	srv.Handle("files.list", func(*deviceapitest.Call) (any, error) {
		return map[string]any{"path": "/", "total": 1, "entries": []any{
			map[string]any{"name": "ok.txt", "type": "file", "size": 3, "mtime": 1},
			map[string]any{"name": "../escape", "type": "file"},
			map[string]any{"name": "evil\u202etxt.exe", "type": "file"},
			map[string]any{"name": "", "type": "dir"},
			map[string]any{"name": "..", "type": "dir"},
			map[string]any{"name": "a\nb", "type": "file"},
			map[string]any{"name": strings.Repeat("x", 300), "type": "file"},
			map[string]any{"name": "weird", "type": "socket", "size": -5, "mtime": -1},
			map[string]any{"name": "big", "type": "dir", "size": 99},
			"not an object",
		}}, nil
	})
	l, err := client(t, srv).Files(t.Context(), "/", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Entries) != 3 || l.Skipped != 7 || l.Total != 10 {
		t.Fatalf("%+v", l)
	}
	if w := l.Entries[1]; w.Type != "other" || w.Size != 0 || w.Mtime != 0 {
		t.Fatalf("%+v", w)
	}
	if b := l.Entries[2]; b.Size != 0 {
		t.Fatalf("%+v", b)
	}
}

func TestReadWriteFile(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	open := func() io.ReadWriteCloser {
		c, ok := srv.SidePipe("files")
		if !ok {
			t.Fatal("no files socket")
		}
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
	body := []byte("hello, shared storage")
	res, err := deviceapi.WriteFile(t.Context(), open(), deviceapi.FileWrite{Path: "/Download/sub/a.txt", Size: int64(len(body))}, bytes.NewReader(body))
	if err != nil || res.Size != int64(len(body)) || len(res.SHA256) != 64 {
		t.Fatalf("%+v %v", res, err)
	}
	info, r, err := deviceapi.ReadFile(t.Context(), open(), deviceapi.FileRead{Path: "/Download/sub/a.txt"})
	if err != nil || info.Size != int64(len(body)) {
		t.Fatal(info, err)
	}
	got, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("%q %v", got, err)
	}
	info, r, err = deviceapi.ReadFile(t.Context(), open(), deviceapi.FileRead{Path: "/Download/sub/a.txt", Offset: 7, Size: 6})
	if err != nil || info.Size != 6 || info.Total != int64(len(body)) {
		t.Fatal(info, err)
	}
	if got, _ := io.ReadAll(r); string(got) != "shared" {
		t.Fatalf("%q", got)
	}
	off := int64(0)
	if _, err := deviceapi.WriteFile(t.Context(), open(), deviceapi.FileWrite{Path: "/Download/sub/a.txt", Size: 5, Offset: &off}, strings.NewReader("HELLO")); err != nil {
		t.Fatal(err)
	}
	if d, _ := srv.FileData("/Download/sub/a.txt"); string(d) != "HELLO, shared storage" {
		t.Fatalf("%q", d)
	}
	if _, _, err := deviceapi.ReadFile(t.Context(), open(), deviceapi.FileRead{Path: "/missing"}); deviceapi.Code(err) != "not_found" {
		t.Fatal(err)
	}
	for _, p := range []string{"/", "/../x", "/Android/data/app/db", "relative"} {
		if _, _, err := deviceapi.ReadFile(t.Context(), open(), deviceapi.FileRead{Path: p}); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("read %q: %v", p, err)
		}
		if _, err := deviceapi.WriteFile(t.Context(), open(), deviceapi.FileWrite{Path: p, Size: 1}, strings.NewReader("x")); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("write %q: %v", p, err)
		}
	}
	if _, err := deviceapi.WriteFile(t.Context(), open(), deviceapi.FileWrite{Path: "/a", Size: deviceapi.MaxFileSize + 1}, strings.NewReader("")); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := deviceapi.WriteFile(t.Context(), open(), deviceapi.FileWrite{Path: "/short", Size: 10}, strings.NewReader("abc")); !errors.Is(err, deviceapi.ErrClosed) {
		t.Fatal(err)
	}
}

func TestReadFileHostileDevice(t *testing.T) {
	tests := []struct {
		name  string
		reply string
		req   deviceapi.FileRead
		want  error
	}{
		{"more than asked", `{"ok":true,"size":10,"total":10,"offset":0}`, deviceapi.FileRead{Path: "/a", Size: 4}, deviceapi.ErrProtocol},
		{"wrong offset", `{"ok":true,"size":1,"total":10,"offset":3}`, deviceapi.FileRead{Path: "/a"}, deviceapi.ErrProtocol},
		{"total too small", `{"ok":true,"size":10,"total":2,"offset":0}`, deviceapi.FileRead{Path: "/a"}, deviceapi.ErrProtocol},
		{"negative", `{"ok":true,"size":-1,"total":2}`, deviceapi.FileRead{Path: "/a"}, deviceapi.ErrProtocol},
		{"no ok", `{"size":1}`, deviceapi.FileRead{Path: "/a"}, deviceapi.ErrProtocol},
		{"garbage", `<html>`, deviceapi.FileRead{Path: "/a"}, deviceapi.ErrProtocol},
		{"refusal", `{"ok":false,"error":{"code":"rejected"}}`, deviceapi.FileRead{Path: "/a"}, &deviceapi.Error{Code: "rejected"}},
		{"bad code", `{"ok":false,"error":{"code":"<b>x</b>"}}`, deviceapi.FileRead{Path: "/a"}, &deviceapi.Error{Code: "internal"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn := scripted(t, func(r *bufio.Reader, w io.Writer) {
				_, _ = r.ReadString('\n')
				_, _ = io.WriteString(w, tt.reply+"\n")
			})
			if _, _, err := deviceapi.ReadFile(t.Context(), conn, tt.req); !errors.Is(err, tt.want) {
				t.Fatalf("got %v want %v", err, tt.want)
			}
		})
	}
	conn := scripted(t, func(r *bufio.Reader, w io.Writer) {
		_, _ = r.ReadString('\n')
		_, _ = io.WriteString(w, `{"ok":true,"size":10,"total":10,"offset":0}`+"\nabc")
	})
	_, body, err := deviceapi.ReadFile(t.Context(), conn, deviceapi.FileRead{Path: "/a"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(body); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncated body: %v", err)
	}
}

func TestWriteFileChecksSum(t *testing.T) {
	conn := scripted(t, func(r *bufio.Reader, w io.Writer) {
		_, _ = r.ReadString('\n')
		_, _ = io.WriteString(w, `{"ok":true}`+"\n")
		_, _ = io.CopyN(io.Discard, r, 3)
		_, _ = io.WriteString(w, `{"ok":true,"path":"/a","size":3,"total":3,"sha256":"`+strings.Repeat("0", 64)+`"}`+"\n")
	})
	if _, err := deviceapi.WriteFile(t.Context(), conn, deviceapi.FileWrite{Path: "/a", Size: 3}, strings.NewReader("abc")); !errors.Is(err, deviceapi.ErrProtocol) {
		t.Fatal(err)
	}
}
