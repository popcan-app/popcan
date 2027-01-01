//go:build it

package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	backup "github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/backup/sftp/sftptest"
)

func itBackups(t *testing.T, owner string) *Backups {
	t.Helper()
	if os.Getenv("POPCAN_IT_BACKUP") == "" {
		t.Skip("POPCAN_IT_BACKUP is not set (scripts/it-backup.sh runs these tests in a container)")
	}
	self, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	return NewBackups(owner, func(context.Context) Config {
		return Config{SidecarImage: os.Getenv("POPCAN_IT_SIDECAR_IMAGE"), Self: self, Log: slog.New(slog.NewTextHandler(os.Stderr, nil))}
	})
}

type itArea struct {
	name   string
	folder string
	url    string
	ends   []backup.End
	files  []backup.File
	args   []backup.Word
	env    []backup.Var
}

func itFolder(t *testing.T, name string) string {
	t.Helper()
	dir, err := os.MkdirTemp("/data", name+"-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func (a itArea) command(mounts []backup.Mount, args ...string) backup.Command {
	c := backup.Command{Area: a.name, Args: slices.Clone(a.args), Mounts: slices.Clone(mounts), Ends: a.ends, Files: append([]backup.File{{Name: "key", Data: backup.NewSecret("test")}}, a.files...)}
	c.Env = append([]backup.Var{{Name: "RESTIC_PASSWORD_FILE", Value: backup.PathOf("key")}}, a.env...)
	if a.url == "" {
		c.Mounts = append(c.Mounts, backup.Mount{Name: "area", Folder: a.folder, Write: true})
		c.Args = append(c.Args, backup.Text("-r"), backup.PathOf("area"))
	} else {
		c.Args = append(c.Args, backup.Text("-r"), backup.Text(a.url))
	}
	for _, s := range args {
		if s == "@data" {
			c.Args = append(c.Args, backup.PathOf("data"))
		} else {
			c.Args = append(c.Args, backup.Text(s))
		}
	}
	if slices.ContainsFunc(mounts, func(m backup.Mount) bool { return m.Name == "data" }) {
		c.Dir = "data"
	}
	return c
}

func itRun(t *testing.T, b *Backups, c backup.Command) string {
	t.Helper()
	var out, said bytes.Buffer
	c.Out, c.Err = &out, &said
	code, err := b.Run(t.Context(), c)
	if err != nil || code != 0 {
		t.Fatalf("code %d, %v: %s %s", code, err, out.String(), said.String())
	}
	return out.String()
}

func itContainers(t *testing.T, b *Backups) int {
	t.Helper()
	_, e := b.p.config(t.Context())
	var found []struct{}
	if err := e.do(t.Context(), http.MethodGet, "/containers/json", mergeQ(filters(map[string][]string{"label": {labelBackup + "=" + b.owner}}), url.Values{"all": {"1"}}), nil, &found); err != nil {
		t.Fatal(err)
	}
	return len(found)
}

func TestITBackupOfAFolder(t *testing.T) {
	b := itBackups(t, "it-folder")
	src, back := itFolder(t, "src"), itFolder(t, "back")
	if err := os.MkdirAll(filepath.Join(src, "skills"), 0o700); err != nil {
		t.Fatal(err)
	}
	want := make([]byte, 3<<20)
	_, _ = rand.Read(want)
	if err := os.WriteFile(filepath.Join(src, "skills", "a"), want, 0o600); err != nil {
		t.Fatal(err)
	}
	a := itArea{name: "popcan", folder: filepath.Join(itFolder(t, "areas"), "popcan")}
	itRun(t, b, a.command(nil, "init"))
	itRun(t, b, a.command([]backup.Mount{{Name: "data", Folder: src}}, "backup", "."))
	itRun(t, b, a.command([]backup.Mount{{Name: "data", Folder: back, Write: true}}, "restore", "latest", "--target", "@data", "--verify"))
	itRun(t, b, a.command(nil, "check", "--read-data"))
	got, err := os.ReadFile(filepath.Join(back, "skills", "a"))
	if err != nil || !bytes.Equal(got, want) {
		t.Fatal(len(got), err)
	}
	itOurs(t, a.folder)
	if n := itContainers(t, b); n != 0 {
		t.Errorf("%d containers stay", n)
	}
}

// itOurs holds every file of an area to the server's user, who has to read, guard and delete it.
func itOurs(t *testing.T, dir string) {
	t.Helper()
	n := 0
	if err := filepath.WalkDir(dir, func(p string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		n++
		fi, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if uid := fi.Sys().(*syscall.Stat_t).Uid; int(uid) != os.Getuid() || fi.Mode().Perm()&0o022 != 0 {
			return fmt.Errorf("%s belongs to %d with %v", p, uid, fi.Mode())
		}
		if fi.Mode().IsRegular() {
			_, err = os.ReadFile(p)
		}
		return err
	}); err != nil || n < 5 {
		t.Fatal(n, err)
	}
}

func phoneFiles() []byte {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	at := time.Unix(981173106, 0)
	const capability = "\x01\x00\x00\x02\x00\x04\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"
	for _, h := range []tar.Header{
		{Name: "data/", Typeflag: tar.TypeDir, Mode: 0o771, Uid: 1000, Gid: 1000},
		{Name: "data/app/", Typeflag: tar.TypeDir, Mode: 0o700, Uid: 10123, Gid: 10123},
		{Name: "data/app/db", Typeflag: tar.TypeReg, Mode: 0o600, Uid: 10123, Gid: 50123, Size: 4},
		{Name: "data/app/hard", Typeflag: tar.TypeLink, Linkname: "data/app/db", Mode: 0o600, Uid: 10123, Gid: 50123},
		{Name: "data/app/soft", Typeflag: tar.TypeSymlink, Linkname: "/nowhere", Mode: 0o777, Uid: 10123, Gid: 10123},
		{Name: "data/closed", Typeflag: tar.TypeReg, Mode: 0, Uid: 1010123, Gid: 1010123, Size: 4},
		{Name: "data/suid", Typeflag: tar.TypeReg, Mode: 0o6755, Uid: 0, Gid: 2000, Size: 4},
		{Name: "data/cap", Typeflag: tar.TypeReg, Mode: 0o755, Size: 4, PAXRecords: map[string]string{"SCHILY.xattr.security.capability": capability, "SCHILY.xattr.user.note": "kept"}},
		{Name: "data/null", Typeflag: tar.TypeChar, Mode: 0o600, Uid: 1000, Gid: 1000, Devmajor: 1, Devminor: 3},
		{Name: "data/pipe", Typeflag: tar.TypeFifo, Mode: 0o600, Uid: 1000, Gid: 1000},
	} {
		h.ModTime = at
		_ = tw.WriteHeader(&h)
		if h.Size > 0 {
			_, _ = io.WriteString(tw, "rows")
		}
	}
	_ = tw.Close()
	return buf.Bytes()
}

// itVolume makes a volume, with files when there are any, and answers how to list what is in it.
func itVolume(t *testing.T, b *Backups, name string, files []byte) func() []string {
	t.Helper()
	_, e := b.p.config(t.Context())
	ctx := context.WithoutCancel(t.Context())
	holder := name + "-holder"
	_ = b.p.removeContainer(ctx, e, holder)
	_ = b.p.removeVolume(ctx, e, name)
	t.Cleanup(func() {
		_ = b.p.removeContainer(ctx, e, holder)
		_ = b.p.removeVolume(ctx, e, name)
	})
	if err := b.p.createVolume(ctx, e, name, nil); err != nil {
		t.Fatal(err)
	}
	cc := confined(os.Getenv("POPCAN_IT_SIDECAR_IMAGE"), "none", nil)
	cc.HostConfig.Mounts = []mount{{Type: "volume", Source: name, Target: "/held"}}
	if err := b.p.createContainer(ctx, e, holder, cc); err != nil {
		t.Fatal(err)
	}
	if len(files) > 0 {
		if err := fill(ctx, e, holder, "/held", files); err != nil {
			t.Fatal(err)
		}
	}
	return func() []string {
		res, err := e.request(ctx, http.MethodGet, "/containers/"+holder+"/archive", url.Values{"path": {"/held/data"}}, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out []string
		tr := tar.NewReader(res.Body)
		for h, err := tr.Next(); err == nil; h, err = tr.Next() {
			b, _ := io.ReadAll(tr)
			out = append(out, fmt.Sprintf("%s %c %o %d:%d %s %d %d,%d %q %q %q", h.Name, h.Typeflag, h.Mode, h.Uid, h.Gid, h.Linkname, h.ModTime.Unix(), h.Devmajor, h.Devminor, b,
				h.PAXRecords["SCHILY.xattr.security.capability"], h.PAXRecords["SCHILY.xattr.user.note"]))
		}
		slices.Sort(out)
		return out
	}
}

func TestITBackupOfThePhone(t *testing.T) {
	b := itBackups(t, "it-phone")
	before := itVolume(t, b, "popcan-it-backup-from", phoneFiles())
	after := itVolume(t, b, "popcan-it-backup-to", nil)
	a := itArea{name: "phone", folder: filepath.Join(itFolder(t, "areas"), "phone")}
	itRun(t, b, a.command(nil, "init"))
	itRun(t, b, a.command([]backup.Mount{{Name: "data", Volume: "popcan-it-backup-from"}}, "backup", "."))
	itOurs(t, a.folder)
	itRun(t, b, a.command([]backup.Mount{{Name: "data", Volume: "popcan-it-backup-to", Write: true}}, "restore", "latest", "--target", "@data", "--sparse", "--verify"))
	itOurs(t, a.folder)
	want, got := before(), after()
	if len(want) != 10 || !strings.Contains(strings.Join(want, "\n"), `\x04`) {
		t.Fatalf("the made-up phone: %q", want)
	}
	if !slices.Equal(got, want) {
		t.Errorf("came back\n%s\nnot\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestITBackupOfALargeFile(t *testing.T) {
	b := itBackups(t, "it-large")
	src := itFolder(t, "src")
	if err := os.Mkdir(filepath.Join(src, backup.VolumeFolder), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(src, backup.VolumeFolder, "large"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range 96 {
		if _, err := f.Write(bytes.Repeat([]byte{byte(i), 1, 7, 9}, 4<<20)); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	a := itArea{name: "phone", folder: filepath.Join(itFolder(t, "areas"), "phone")}
	itRun(t, b, a.command(nil, "init"))
	itRun(t, b, a.command([]backup.Mount{{Name: "data", Folder: src}}, "backup", "."))
	begin := time.Now()
	for range 2 {
		itVolume(t, b, "popcan-it-large-to", nil)
		itRun(t, b, a.command([]backup.Mount{{Name: "data", Volume: "popcan-it-large-to", Write: true}}, "restore", "latest", "--target", "@data", "--sparse", "--verify"))
	}
	t.Logf("restored twice in %s", time.Since(begin).Round(time.Second))
}

func manyFiles(n int) []byte {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{Name: "data/", Typeflag: tar.TypeDir, Mode: 0o771, Uid: 1000, Gid: 1000})
	for i := range n {
		dir := "data/" + strconv.Itoa(i/1000) + "/"
		if i%1000 == 0 {
			_ = tw.WriteHeader(&tar.Header{Name: dir, Typeflag: tar.TypeDir, Mode: 0o700, Uid: 10123, Gid: 10123})
		}
		text := strings.Repeat(strconv.Itoa(i)+" ", 600)
		_ = tw.WriteHeader(&tar.Header{Name: dir + strconv.Itoa(i), Mode: 0o600, Uid: 10123, Gid: 10123, Size: int64(len(text))})
		_, _ = io.WriteString(tw, text)
	}
	_ = tw.Close()
	return buf.Bytes()
}

func TestITNightVeryManyFilesOfThePhoneComeBack(t *testing.T) {
	b := itBackups(t, "it-many")
	itVolume(t, b, "popcan-it-many-from", manyFiles(300_000))
	itVolume(t, b, "popcan-it-many-to", nil)
	a := itArea{name: "phone", folder: filepath.Join(itFolder(t, "areas"), "phone")}
	itRun(t, b, a.command(nil, "init"))
	itRun(t, b, a.command([]backup.Mount{{Name: "data", Volume: "popcan-it-many-from"}}, "backup", "."))
	begin := time.Now()
	itRun(t, b, a.command([]backup.Mount{{Name: "data", Volume: "popcan-it-many-to", Write: true}}, "restore", "latest", "--target", "@data", "--sparse"))
	t.Logf("restored in %s", time.Since(begin).Round(time.Second))
}

// restServer is as much of restic's own server as a backup needs.
type restServer struct {
	mu    sync.Mutex
	files map[string][]byte
}

func (s *restServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	defer s.mu.Unlock()
	name := strings.TrimPrefix(r.URL.Path, "/")
	switch {
	case r.Method == http.MethodPost && r.URL.Query().Get("create") != "":
	case r.Method == http.MethodPost:
		s.files[name] = body
	case r.Method == http.MethodDelete:
		delete(s.files, name)
	case strings.HasSuffix(name, "/"):
		type entry struct {
			Name string `json:"name"`
			Size int    `json:"size"`
		}
		out := []entry{}
		for k, v := range s.files {
			if n, ok := strings.CutPrefix(k, name); ok {
				out = append(out, entry{n, len(v)})
			}
		}
		w.Header().Set("Content-Type", "application/vnd.x.restic.rest.v2")
		_ = json.NewEncoder(w).Encode(out)
	default:
		b, ok := s.files[name]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
	}
}

func itAddress(t *testing.T) string {
	t.Helper()
	found, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range found {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && n.IP.To4() != nil {
			return n.IP.String()
		}
	}
	t.Fatal("no address")
	return ""
}

func itServer(t *testing.T, h http.Handler, secure bool) (*httptest.Server, backup.End) {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", net.JoinHostPort(itAddress(t), "0"))
	if err != nil {
		t.Fatal(err)
	}
	s := &httptest.Server{Listener: ln, Config: &http.Server{Handler: h}}
	if s.Start(); secure {
		s.Close()
		if ln, err = (&net.ListenConfig{}).Listen(t.Context(), "tcp", ln.Addr().String()); err != nil {
			t.Fatal(err)
		}
		s = &httptest.Server{Listener: ln, Config: &http.Server{Handler: h}}
		s.StartTLS()
	}
	t.Cleanup(s.Close)
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	n, _ := strconv.Atoi(port)
	return s, backup.End{Host: host, Port: n}
}

func itRoundTrip(t *testing.T, b *Backups, a itArea) {
	t.Helper()
	src, back := itFolder(t, "src"), itFolder(t, "back")
	want := make([]byte, 40<<20)
	_, _ = rand.Read(want)
	if err := os.WriteFile(filepath.Join(src, "a"), want, 0o600); err != nil {
		t.Fatal(err)
	}
	itRun(t, b, a.command(nil, "init"))
	itRun(t, b, a.command([]backup.Mount{{Name: "data", Folder: src}}, "backup", "."))
	itRun(t, b, a.command([]backup.Mount{{Name: "data", Folder: back, Write: true}}, "restore", "latest", "--target", "@data", "--verify"))
	if got, err := os.ReadFile(filepath.Join(back, "a")); err != nil || !bytes.Equal(got, want) {
		t.Fatal(len(got), err)
	}
}

func TestITBackupToAPlace(t *testing.T) {
	b := itBackups(t, "it-place")
	for name, secure := range map[string]bool{"plain": false, "tls": true} {
		t.Run(name, func(t *testing.T) {
			s, end := itServer(t, &restServer{files: map[string][]byte{}}, secure)
			itRoundTrip(t, b, itArea{name: "away", url: "rest:" + s.URL + "/", ends: []backup.End{end}, args: []backup.Word{backup.Text("--insecure-tls")}})
		})
	}
	t.Run("sftp", func(t *testing.T) {
		login := sftptest.Serve(t, itAddress(t), func(rw io.ReadWriter) {
			c := exec.Command("/usr/lib/ssh/sftp-server")
			c.Stdin, c.Stdout = rw, rw
			_ = c.Run()
		})
		f, err := login.File("sftp")
		if err != nil {
			t.Fatal(err)
		}
		a := itArea{
			name: "nas", url: "sftp:" + login.Host + ":" + filepath.Join(itFolder(t, "nas"), "area"), ends: []backup.End{{Host: login.Host, Port: login.Port}},
			files: []backup.File{f}, args: []backup.Word{backup.Text("-o"), {Text: "sftp.command=" + backup.SFTPCommand, Path: "sftp"}},
		}
		itRoundTrip(t, b, a)
		other := sftptest.ServeKey(t, itAddress(t), func(io.ReadWriter) {})
		login.HostKey = other.HostKey
		if a.files[0], err = login.File("sftp"); err != nil {
			t.Fatal(err)
		}
		c := a.command(nil, "snapshots")
		var said bytes.Buffer
		c.Err = &said
		if code, err := b.Run(t.Context(), c); err != nil || code == 0 || !strings.Contains(said.String(), backup.HostKeyChanged) {
			t.Errorf("another key: %d %v %s", code, err, said.String())
		}
	})
	if n := itContainers(t, b); n != 0 {
		t.Errorf("%d containers stay", n)
	}
}

func TestITBackupReachesNothingButItsPlace(t *testing.T) {
	b := itBackups(t, "it-walls")
	var hits atomic.Int32
	_, place := itServer(t, http.NotFoundHandler(), false)
	other, _ := itServer(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }), false)
	for name, c := range map[string]struct {
		ends []backup.End
		env  []backup.Var
	}{
		"through the proxy":  {ends: []backup.End{place}},
		"around the proxy":   {ends: []backup.End{place}, env: []backup.Var{{Name: "NO_PROXY", Value: backup.Text("*")}}},
		"without any place":  {},
		"with a proxy named": {env: []backup.Var{{Name: "HTTP_PROXY", Value: backup.Text(other.URL)}}},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
		a := itArea{name: "walls", url: "rest:" + other.URL + "/", ends: c.ends, env: c.env}
		if code, err := b.Run(ctx, a.command(nil, "snapshots")); err == nil && code == 0 {
			t.Errorf("%s: it works", name)
		}
		cancel()
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("another address was reached %d times", n)
	}
	if n := itContainers(t, b); n != 0 {
		t.Errorf("%d containers stay", n)
	}
}

func TestITBackupOfAPlaceThatIsAway(t *testing.T) {
	b := itBackups(t, "it-away")
	b.away = time.Second
	s, end := itServer(t, http.NotFoundHandler(), false)
	s.Close()
	a := itArea{name: "away", url: "rest:" + s.URL + "/", ends: []backup.End{end}}
	at := time.Now()
	if _, err := b.Run(t.Context(), a.command(nil, "snapshots")); !errors.Is(err, backup.ErrPlaceGone) || time.Since(at) > 20*time.Second {
		t.Fatal(err, time.Since(at))
	}
	if n := itContainers(t, b); n != 0 {
		t.Errorf("%d containers stay", n)
	}
}

func TestITBackupStopsAndIsSwept(t *testing.T) {
	b, stranger := itBackups(t, "it-stop"), itBackups(t, "it-stranger")
	asked, open := make(chan struct{}, 8), make(chan struct{})
	defer close(open)
	s, end := itServer(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		asked <- struct{}{}
		<-open
	}), false)
	a := itArea{name: "slow", url: "rest:" + s.URL + "/", ends: []backup.End{end}}
	own := errors.New("stopped by the owner")
	ctx, cancel := context.WithCancelCause(t.Context())
	ended := make(chan error, 1)
	run := func(ctx context.Context) {
		_, err := b.Run(ctx, a.command(nil, "snapshots"))
		ended <- err
	}
	begun := func() {
		t.Helper()
		select {
		case <-asked:
		case err := <-ended:
			t.Fatal("ended before it asked: ", err)
		}
	}
	go run(ctx)
	begun()
	at := time.Now()
	cancel(own)
	if err := <-ended; !errors.Is(err, own) || time.Since(at) > 20*time.Second {
		t.Fatal(err, time.Since(at))
	}
	t.Log("ended after", time.Since(at).Round(time.Millisecond))
	if n := itContainers(t, b); n != 0 {
		t.Fatalf("%d containers stay", n)
	}
	go run(t.Context())
	begun()
	if err := stranger.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := itContainers(t, b); n != 2 {
		t.Fatalf("%d containers after the sweep of another server", n)
	}
	if err := b.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	<-ended
	if n := itContainers(t, b); n != 0 {
		t.Fatalf("%d containers stay after the sweep", n)
	}
}

func TestITResticIsAnEngine(t *testing.T) {
	b := itBackups(t, "it-engine")
	t.Setenv("TMPDIR", itFolder(t, "engine"))
	enginetest.Run(t, func(t *testing.T) enginetest.Fixture { return enginetest.Folders(t, restic.New(b)) })
}

func itS3(t *testing.T) places.Place {
	t.Helper()
	at := net.JoinHostPort(itAddress(t), "7070")
	c := exec.CommandContext(t.Context(), "versitygw", "--quiet", "--region", "home", "--port", at, "posix", itFolder(t, "s3"))
	c.Env = append(os.Environ(), "ROOT_ACCESS_KEY=testkey", "ROOT_SECRET_KEY=testsecret")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.Process.Kill()
		_ = c.Wait()
	})
	for range 200 {
		if raw, err := net.DialTimeout("tcp", at, time.Second); err == nil {
			_ = raw.Close()
			return places.Place{Name: "S3", Kind: places.KindS3, Address: "http://" + at, Region: "home", Bucket: "copies", AccessKey: "testkey", Secret: backup.NewSecret("testsecret")}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("versitygw does not listen")
	return places.Place{}
}

func itSFTP(t *testing.T) places.Place {
	t.Helper()
	s := sftptest.Serve(t, itAddress(t), func(rw io.ReadWriter) {
		c := exec.Command("/usr/lib/ssh/sftp-server")
		c.Stdin, c.Stdout = rw, rw
		_ = c.Run()
	})
	return places.Place{Name: "NAS", Kind: places.KindSFTP, Host: s.Host, Port: s.Port, User: s.User, HostKey: s.HostKey, Password: s.Password, Folder: itFolder(t, "nas")}
}

func TestITResticAtEveryKindOfPlace(t *testing.T) {
	b := itBackups(t, "it-kinds")
	root := itFolder(t, "kinds")
	t.Setenv("TMPDIR", root)
	disks := &enginetest.Disks{Root: filepath.Join(root, "disks")}
	o := places.Options{Keys: filepath.Join(root, "backup-keys"), Areas: filepath.Join(root, "areas"), Disks: disks}
	if _, err := disks.Add("usb"); err != nil {
		t.Fatal(err)
	}
	book, err := places.Open(o)
	if err != nil {
		t.Fatal(err)
	}
	e, key := restic.New(b), backup.NewSecret("the common key")
	trip := func(t *testing.T, p places.Place, hint string) {
		t.Helper()
		a, err := book.Area(t.Context(), p, "popcan", key, hint)
		if err != nil {
			t.Fatal(err)
		}
		enginetest.Trip(t, e, a)
		if err := book.Hold(t.Context(), e, a); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("here", func(t *testing.T) { trip(t, book.List()[0], "") })
	for name, p := range map[string]places.Place{"disk": {Name: "USB disk", Kind: places.KindDisk, Disk: enginetest.DiskID("usb")}, "sftp": itSFTP(t), "s3": itS3(t)} {
		t.Run(name, func(t *testing.T) {
			var got places.Tried
			at := time.Now()
			p, err := book.Save(t.Context(), p, func(ctx context.Context, p places.Place) (err error) {
				got, err = book.Try(ctx, e, p, places.Trial{Thing: "popcan", Key: key})
				return err
			})
			if err != nil || !got.Made || got.KeepsAll {
				t.Fatalf("%+v %v", got, err)
			}
			t.Log("the test of the place took", time.Since(at).Round(10*time.Millisecond))
			trip(t, p, got.Hint)
		})
	}
	if n := itContainers(t, b); n != 0 {
		t.Errorf("%d containers stay", n)
	}
}
