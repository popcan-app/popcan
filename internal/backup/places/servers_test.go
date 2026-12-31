package places

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/backup/sftp"
)

// TestMain makes this binary the popcan restic starts for SFTP.
func TestMain(m *testing.M) {
	if len(os.Args) == 4 && strings.Join(os.Args[1:3], " ") == "sidecar sftp" {
		if sftp.Helper(context.Background(), os.Args[3:], os.Stdin, os.Stdout, os.Stderr) != nil {
			os.Exit(1)
		}
		return
	}
	os.Exit(withHelper(m))
}

func withHelper(m *testing.M) int {
	dir, err := os.MkdirTemp("", "places-")
	if err != nil {
		return 1
	}
	defer os.RemoveAll(dir)
	me, err := os.Executable()
	if errors.Join(err, os.Symlink(me, filepath.Join(dir, "popcan")), os.Setenv("PATH", dir+":"+os.Getenv("PATH"))) != nil {
		return 1
	}
	return m.Run()
}

// program finds a pinned one. Without it a test is skipped here and fails in CI.
func program(t *testing.T, name string) string {
	t.Helper()
	at, err := exec.LookPath(name)
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal(name + " is not installed")
		}
		t.Skip(name + " is not installed")
	}
	return at
}

func signer(t *testing.T) ssh.Signer {
	t.Helper()
	k, err := newKey()
	must(t, err)
	s, err := ssh.ParsePrivateKey([]byte(k.Open()))
	must(t, err)
	return s
}

func hostLine(t *testing.T) string { return line(signer(t).PublicKey()) }

type sshServer struct {
	port int
	key  atomic.Pointer[ssh.ServerConfig]
	base *ssh.ServerConfig
	sftp string
}

func (s *sshServer) show(keys ...ssh.Signer) {
	c := *s.base
	for _, k := range keys {
		c.AddHostKey(k)
	}
	s.key.Store(&c)
}

func listen(t *testing.T) (net.Listener, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	return ln, ln.Addr().(*net.TCPAddr).Port
}

// serve starts an SSH server with one user. With sftp it hands the streams to that program, in its folder.
func serve(t *testing.T, c *ssh.ServerConfig, sftp, dir string) *sshServer {
	t.Helper()
	ln, port := listen(t)
	s := &sshServer{port: port, base: c, sftp: sftp}
	s.show(signer(t))
	go func() {
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			go s.talk(raw, dir)
		}
	}()
	return s
}

func (s *sshServer) talk(raw net.Conn, dir string) {
	defer raw.Close()
	_, chans, reqs, err := ssh.NewServerConn(raw, s.key.Load())
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for n := range chans {
		c, asked, err := n.Accept()
		if err != nil {
			return
		}
		go func() {
			for r := range asked {
				ok := r.Type == "subsystem" && s.sftp != ""
				_ = r.Reply(ok, nil)
				if !ok {
					continue
				}
				if s.sftp == "-" {
					_ = c.Close()
					continue
				}
				x := exec.Command(s.sftp)
				x.Dir, x.Stdin, x.Stdout = dir, c, c
				_ = x.Run()
				_ = c.Close()
			}
		}()
	}
}

func byPassword(text string) *ssh.ServerConfig {
	return &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, got []byte) (*ssh.Permissions, error) {
		if string(got) != text {
			return nil, errors.New("no")
		}
		return nil, nil
	}}
}

func byKey(line string) *ssh.ServerConfig {
	return &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if !strings.HasPrefix(line, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))) {
			return nil, errors.New("no")
		}
		return nil, nil
	}}
}

func nas(t *testing.T, b *Book, s *sshServer) Place {
	t.Helper()
	k, err := b.Look(t.Context(), "127.0.0.1", s.port)
	must(t, err)
	if !strings.HasPrefix(k.Fingerprint, "SHA256:") {
		t.Fatal(k)
	}
	return Place{Name: "NAS", Kind: KindSFTP, Host: "127.0.0.1", Port: s.port, User: "copies", HostKey: k.Line}
}

func TestTheSignInAtAnSFTPServer(t *testing.T) {
	t.Parallel()
	b := open(t, options(t))
	public, err := b.PublicKey()
	must(t, err)

	s := serve(t, byKey(public), "-", "")
	p := nas(t, b, s)
	p.ByKey = true
	p = save(t, b, p)
	must(t, b.knock(t.Context(), p))
	if got, err := p.PublicKey(); err != nil || got != public {
		t.Fatal(got, err)
	}

	other := open(t, options(t))
	q := p
	q.ID = ""
	if err := other.knock(t.Context(), save(t, other, q)); !errors.Is(err, ErrSignIn) {
		t.Fatal("another key is let in:", err)
	}

	s.show(signer(t))
	if err := b.knock(t.Context(), p); !errors.Is(err, engine.ErrHostKey) {
		t.Fatal("another host is not noticed:", err)
	}
	raw, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	ec, err := ssh.NewSignerFromKey(raw)
	must(t, err)
	s.show(ec)
	if err := b.knock(t.Context(), p); !errors.Is(err, engine.ErrHostKey) {
		t.Fatal("a host with another kind of key is not noticed:", err)
	}

	first := signer(t)
	s.show(first)
	p.HostKey = line(first.PublicKey())
	s.show(ec, first)
	must(t, b.knock(t.Context(), p))
}

func TestAPasswordIsAskedInTwoWays(t *testing.T) {
	t.Parallel()
	b := open(t, options(t))
	asks := &ssh.ServerConfig{KeyboardInteractiveCallback: func(_ ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
		got, err := ask("", "", []string{"Password: "}, []bool{false})
		if err != nil || len(got) != 1 || got[0] != "pass word" {
			return nil, errors.New("no")
		}
		return nil, nil
	}}
	for name, c := range map[string]*ssh.ServerConfig{"password": byPassword("pass word"), "question": asks} {
		s := serve(t, c, "-", "")
		p := nas(t, b, s)
		p.Password = engine.NewSecret("pass word")
		must(t, b.knock(t.Context(), p))
		p.Password = engine.NewSecret("wrong")
		if err := b.knock(t.Context(), p); !errors.Is(err, ErrSignIn) {
			t.Errorf("%s: %v", name, err)
		}
	}
	s := serve(t, byPassword("pass word"), "", "")
	p := nas(t, b, s)
	p.Password = engine.NewSecret("pass word")
	if err := b.knock(t.Context(), p); !errors.Is(err, ErrNoSFTP) {
		t.Error(err)
	}
}

func TestWhatAnswersInsteadHasAName(t *testing.T) {
	t.Parallel()
	b := open(t, options(t))
	plain := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(plain.Close)
	secure := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(secure.Close)
	secure.Config.ErrorLog = nil
	at := func(s *httptest.Server) string { return s.Listener.Addr().String() }
	port := plain.Listener.Addr().(*net.TCPAddr).Port
	if _, err := b.Look(t.Context(), "127.0.0.1", port); !errors.Is(err, ErrProtocol) {
		t.Error(err)
	}
	ln, closed := listen(t)
	_ = ln.Close()
	if _, err := b.Look(t.Context(), "127.0.0.1", closed); !errors.Is(err, engine.ErrPlaceGone) {
		t.Error(err)
	}
	for address, want := range map[string]error{
		"http://" + at(plain):                     nil,
		"https://" + at(plain):                    ErrProtocol,
		"https://" + at(secure):                   ErrCertificate,
		"http://" + hostPort("127.0.0.1", closed): engine.ErrPlaceGone,
	} {
		if err := b.knock(t.Context(), Place{Kind: KindS3, Address: address}); !errors.Is(err, want) {
			t.Errorf("%s: %v", address, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	silent, quiet := listen(t)
	go func() {
		if _, err := silent.Accept(); err == nil {
			cancel()
		}
	}()
	if _, err := b.Look(ctx, "127.0.0.1", quiet); !errors.Is(err, engine.ErrPlaceGone) {
		t.Error(err)
	}
}

func newReal(t *testing.T) engine.Engine {
	t.Helper()
	return restic.New(enginetest.Local{Program: enginetest.Program(t, restic.Version), Cache: t.TempDir()})
}

func start(t *testing.T, env []string, port int, bin string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	c := exec.CommandContext(ctx, bin, args...)
	c.Env = append(os.Environ(), env...)
	must(t, c.Start())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_ = c.Wait()
	}()
	t.Cleanup(func() {
		cancel()
		<-ended
	})
	for deadline := time.Now().Add(20 * time.Second); ; {
		select {
		case <-ended:
			t.Fatal(filepath.Base(bin) + " ended: " + c.ProcessState.String())
		default:
		}
		raw, err := net.DialTimeout("tcp", hostPort("127.0.0.1", port), time.Second)
		if err == nil {
			_ = raw.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatal(filepath.Base(bin) + " does not listen")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

var ports atomic.Int32

// freePort takes one below those the system gives to whoever asks for any, so no other test gets it before the server listens.
func freePort(t *testing.T) int {
	t.Helper()
	for range 100 {
		port := 20000 + (os.Getpid()*10+int(ports.Add(1)))%10000
		ln, err := net.Listen("tcp", hostPort("127.0.0.1", port))
		if err == nil {
			must(t, ln.Close())
			return port
		}
	}
	t.Fatal("no port is free")
	return 0
}

func proven(t *testing.T, b *Book, e engine.Engine, p Place) Place {
	t.Helper()
	b.limit = 5 * time.Minute
	var got Tried
	p, err := b.Save(t.Context(), p, func(ctx context.Context, p Place) (err error) {
		got, err = b.Try(ctx, e, p, Trial{Thing: "popcan", Key: key})
		return err
	})
	must(t, err)
	if !got.Made || got.KeepsAll || got.Hint == "" {
		t.Fatalf("%+v", got)
	}
	a, err := b.Area(t.Context(), p, "popcan", key, got.Hint)
	must(t, err)
	must(t, b.Hold(t.Context(), e, a))
	must(t, b.Hold(t.Context(), e, a))
	other := open(t, options(t))
	if err := other.Hold(t.Context(), e, a); !errors.Is(err, ErrTaken) {
		t.Fatal(err)
	}
	keys, err := e.Keys(t.Context(), a)
	must(t, err)
	if len(keys) != 2 {
		t.Fatalf("%d keys, want the common one and the writer's", len(keys))
	}
	enginetest.Trip(t, e, a)
	return p
}

func TestResticOnThisServerAndADisk(t *testing.T) {
	t.Parallel()
	e, b := newReal(t), open(t, options(t))
	a, err := b.Area(t.Context(), b.here(), "popcan", key, "")
	must(t, err)
	must(t, b.Hold(t.Context(), e, a))
	enginetest.Trip(t, e, a)
	proven(t, b, e, disk())
}

func TestResticInARealS3(t *testing.T) {
	t.Parallel()
	e, bin, port, root := newReal(t), program(t, "versitygw"), freePort(t), t.TempDir()
	secret := "a+/=:!$&()*,-.<>?@[]^_{|}~"
	start(t, []string{"ROOT_ACCESS_KEY=testkey", "ROOT_SECRET_KEY=" + secret}, port, bin, "--quiet", "--region", "home", "--port", "127.0.0.1:"+strconv.Itoa(port), "posix", root)
	b := open(t, options(t))
	p := bucket()
	p.Address, p.Region, p.Folder, p.AccessKey, p.Secret = "http://127.0.0.1:"+strconv.Itoa(port), "home", "a folder/Ä", "testkey", engine.NewSecret(secret)
	b.limit = 5 * time.Minute
	bad := p
	bad.Secret = engine.NewSecret("wrong")
	var tr *Trouble
	if _, err := b.Save(t.Context(), bad, func(ctx context.Context, p Place) error {
		_, err := b.Try(ctx, e, p, Trial{Thing: "popcan", Key: key})
		return err
	}); !errors.As(err, &tr) || tr.Step != StepMake || !errors.Is(err, engine.ErrRefused) {
		t.Fatal(err)
	}
	p = proven(t, b, e, p)
	if _, err := os.Stat(filepath.Join(root, "copies", "a folder", "Ä", prefix+p.Server, "popcan", "config")); err != nil {
		t.Fatal("the area is not where it should be:", err)
	}
}

func TestResticOverRealSSH(t *testing.T) {
	t.Parallel()
	e, server := newReal(t), ""
	for _, at := range []string{"/usr/libexec/sftp-server", "/usr/lib/openssh/sftp-server", "/usr/lib/ssh/sftp-server"} {
		if _, err := os.Stat(at); err == nil {
			server = at
		}
	}
	if server == "" {
		t.Skip("no sftp-server on this machine")
	}
	b, home := open(t, options(t)), t.TempDir()
	public, err := b.PublicKey()
	must(t, err)
	s := serve(t, byKey(public), server, home)
	p := nas(t, b, s)
	p.ByKey, p.Folder = true, "my copies"
	p = proven(t, b, e, p)
	if _, err := os.Stat(filepath.Join(home, "my copies", prefix+p.Server, "popcan", "config")); err != nil {
		t.Fatal("a folder without a slash is not in the home of the user:", err)
	}
	a, err := b.Area(t.Context(), p, "popcan", key, "")
	must(t, err)
	s.show(signer(t))
	if _, err := e.Keys(t.Context(), a); !errors.Is(err, engine.ErrHostKey) {
		t.Fatal(err)
	}

	s = serve(t, byPassword("pass word"), server, home)
	p = nas(t, b, s)
	p.Password, p.Folder = engine.NewSecret("pass word"), filepath.Join(home, "volume")
	p = save(t, b, p)
	a, err = b.Area(t.Context(), p, "popcan", key, "")
	must(t, err)
	must(t, e.Init(t.Context(), a, nil))
	if _, err := os.Stat(filepath.Join(home, "volume", prefix+p.Server, "popcan", "config")); err != nil {
		t.Fatal("a folder with a slash is not where it says:", err)
	}
}

func TestAPlaceThatKeepsEverything(t *testing.T) {
	t.Parallel()
	e, bin, port := newReal(t), program(t, "rest-server"), freePort(t)
	start(t, nil, port, bin, "--append-only", "--no-auth", "--listen", "127.0.0.1:"+strconv.Itoa(port), "--path", t.TempDir())
	a := engine.Area{Name: "popcan-rest", Key: key, Reach: engine.Reach{
		URL: "rest:http://127.0.0.1:" + strconv.Itoa(port) + "/popcan/", Ends: []engine.End{{Host: "127.0.0.1", Port: port}},
	}}
	for range 2 {
		got, err := prove(t.Context(), e, a, nil)
		if err != nil || !got.KeepsAll {
			t.Fatalf("%+v %v", got, err)
		}
	}
	keys, err := e.Keys(t.Context(), a)
	must(t, err)
	if len(keys) != 2 {
		t.Fatalf("%d keys", len(keys))
	}
}

func TestKeyFilesArePutBack(t *testing.T) {
	t.Parallel()
	e, b := newReal(t), open(t, options(t))
	a, err := b.Area(t.Context(), b.here(), "popcan", key, "")
	must(t, err)
	if err := b.GuardKeys(a, nil); !errors.Is(err, engine.ErrNoArea) {
		t.Fatal(err)
	}
	must(t, e.Init(t.Context(), a, nil))
	second := engine.NewSecret("second")
	_, err = e.AddKey(t.Context(), a, second, "second")
	must(t, err)
	ids := func() (out []string) {
		keys, err := e.Keys(t.Context(), a)
		must(t, err)
		for _, k := range keys {
			out = append(out, k.ID)
		}
		return out
	}
	must(t, b.GuardKeys(a, ids()))
	if back, err := b.MendKeys(a); err != nil || len(back) != 0 {
		t.Fatal(back, err)
	}
	dir := filepath.Join(a.Reach.Folder, dirKeys)
	files, err := os.ReadDir(dir)
	must(t, err)
	if len(files) != 2 {
		t.Fatal(len(files))
	}
	must(t, os.Remove(filepath.Join(dir, files[0].Name())))
	must(t, os.Chmod(filepath.Join(dir, files[1].Name()), 0o600))
	must(t, os.Truncate(filepath.Join(dir, files[1].Name()), 0))
	if _, err := e.Keys(t.Context(), a); err == nil {
		t.Fatal("the area opens without its keys")
	}
	if back, err := b.MendKeys(a); err != nil || len(back) != 2 {
		t.Fatal(back, err)
	}
	if len(ids()) != 2 {
		t.Fatal("a key is missing")
	}
	other := a
	other.Key = second
	if _, err := e.Keys(t.Context(), other); err != nil {
		t.Fatal(err)
	}

	var gone string
	keys, err := e.Keys(t.Context(), a)
	must(t, err)
	for _, k := range keys {
		if !k.Current {
			gone = k.ID
		}
	}
	must(t, e.RemoveKey(t.Context(), a, gone))
	must(t, b.GuardKeys(a, ids()))
	if back, err := b.MendKeys(a); err != nil || len(back) != 0 {
		t.Fatal("a removed key comes back:", back, err)
	}
	if err := b.GuardKeys(a, []string{gone}); !errors.Is(err, engine.ErrKey) {
		t.Fatal(err)
	}
	must(t, b.DropKeys(a.Name))
	if err := b.DropKeys(".."); !errors.Is(err, engine.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := b.MendKeys(engine.Area{Name: "x", Key: key, Reach: engine.Reach{URL: "s3:x", Ends: []engine.End{{Host: "x", Port: 1}}}}); !errors.Is(err, engine.ErrInvalid) {
		t.Fatal(err)
	}
}
