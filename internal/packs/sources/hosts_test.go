package sources

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"go.yaml.in/yaml/v3"
	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	secretsmemory "github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/workspace"
)

var gitEnv = []string{
	"PATH=" + os.Getenv("PATH"), "HOME=/nonexistent", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0",
	"GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=ada@example.org", "GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=ada@example.org",
}

// repo is a repository on a host, changed with the git program itself.
type repo struct {
	t    testing.TB
	root string
	name string
}

func newRepo(t testing.TB, root, name string) *repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	r := &repo{t: t, root: root, name: name}
	if err := os.MkdirAll(r.dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	r.git("init", "-q", "-b", "main")
	r.git("config", "receive.denyCurrentBranch", "ignore")
	r.git("config", "http.receivepack", "false")
	r.git("config", "uploadpack.allowFilter", "true")
	return r
}

func (r *repo) dir() string { return filepath.Join(r.root, r.name) }

func (r *repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.CommandContext(r.t.Context(), "git", append([]string{"-C", r.dir()}, args...)...)
	cmd.Env = gitEnv
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *repo) write(files map[string]string) {
	r.t.Helper()
	for at, text := range files {
		at = filepath.Join(r.dir(), at)
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.WriteFile(at, []byte(text), 0o600)); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r *repo) commit(files map[string]string) string {
	r.t.Helper()
	r.write(files)
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", "change")
	return r.git("rev-parse", "HEAD")
}

func (r *repo) withdraw(text string) {
	r.t.Helper()
	r.git("checkout", "-q", "--orphan", "withdrawn")
	r.git("rm", "-rfq", ".")
	r.commit(map[string]string{packfile.WithdrawnFile: text})
	r.git("checkout", "-q", "main")
}

func pack(id string, version int, more ...string) map[string]string {
	at := "packs/" + id + "/"
	out := map[string]string{at + "pack.yaml": fmt.Sprintf("format: 1\nversion: %d\nname: %s\n", version, id), at + "files/workflows/" + id + "/index.ts": "export const v = 1\n"}
	for i := 0; i+1 < len(more); i += 2 {
		out[at+more[i]] = more[i+1]
	}
	return out
}

func join(all ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range all {
		maps.Copy(out, m)
	}
	return out
}

type web struct {
	*httptest.Server
	asked   atomic.Int64
	fetched atomic.Int64
	instead atomic.Pointer[http.HandlerFunc]
}

func (w *web) answer(f http.HandlerFunc) {
	if f == nil {
		w.instead.Store(nil)
		return
	}
	w.instead.Store(&f)
}

func overHTTPS(t testing.TB, root string) *web {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	out, err := exec.CommandContext(t.Context(), "git", "--exec-path").Output()
	if err != nil {
		t.Fatal(err)
	}
	backend := filepath.Join(strings.TrimSpace(string(out)), "git-http-backend")
	if _, err := os.Stat(backend); err != nil {
		t.Skip("git-http-backend is not installed")
	}
	h := &cgi.Handler{Path: backend, Env: append(slices.Clone(gitEnv), "GIT_PROJECT_ROOT="+root, "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=safe.directory", "GIT_CONFIG_VALUE_0=*"), Stderr: io.Discard}
	w := &web{}
	w.Server = httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if f := w.instead.Load(); f != nil {
			(*f)(rw, r)
			return
		}
		if r.Method == http.MethodPost {
			w.fetched.Add(1)
		} else {
			w.asked.Add(1)
		}
		h.ServeHTTP(rw, r)
	}))
	t.Cleanup(w.Close)
	return w
}

func (w *web) roots() *x509.CertPool {
	p := x509.NewCertPool()
	p.AddCert(w.Certificate())
	return p
}

type sshHost struct {
	ln    net.Listener
	root  string
	mu    sync.Mutex
	keys  []ssh.Signer
	allow map[string]bool
	conns sync.WaitGroup
}

func newSigner(t testing.TB) ssh.Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func overSSH(t testing.TB, root string) *sshHost {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := &sshHost{ln: ln, root: root, keys: []ssh.Signer{newSigner(t)}, allow: map[string]bool{}}
	h.conns.Go(func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			h.conns.Go(func() { h.serve(c) })
		}
	})
	t.Cleanup(func() {
		_ = ln.Close()
		h.conns.Wait()
	})
	return h
}

func (h *sshHost) address(name string) string {
	return "ssh://git@" + h.ln.Addr().String() + "/" + name
}

func (h *sshHost) let(line string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err == nil {
		h.allow[string(k.Marshal())] = true
	}
}

func (h *sshHost) show(keys ...ssh.Signer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.keys = keys
}

func (h *sshHost) serve(raw net.Conn) {
	defer func() { _ = raw.Close() }()
	h.mu.Lock()
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		if !h.allow[string(k.Marshal())] {
			return nil, errors.New("unknown key")
		}
		return &ssh.Permissions{}, nil
	}}
	for _, k := range h.keys {
		cfg.AddHostKey(k)
	}
	h.mu.Unlock()
	conn, chans, reqs, err := ssh.NewServerConn(raw, cfg)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		ch, creqs, err := nc.Accept()
		if err != nil {
			return
		}
		req := <-creqs
		if req == nil {
			return
		}
		_ = req.Reply(true, nil)
		go ssh.DiscardRequests(creqs)
		service, at, _ := strings.Cut(string(req.Payload[4:]), " ")
		at = filepath.Join(h.root, strings.Trim(at, "'"))
		if _, err := os.Stat(at); err != nil {
			_, _ = io.WriteString(ch.Stderr(), "ERROR: Repository not found.\n")
		} else if service == uploadPack || service == receivePack {
			cmd := exec.CommandContext(context.Background(), "git", strings.TrimPrefix(service, "git-"), at)
			cmd.Env, cmd.Stdout, cmd.Stderr = gitEnv, ch, ch.Stderr()
			in, err := cmd.StdinPipe()
			if err == nil && cmd.Start() == nil {
				go func() {
					_, _ = io.Copy(in, ch)
					_ = in.Close()
				}()
				_ = cmd.Wait()
			}
		}
		_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
		_ = ch.Close()
	}
}

func fakeParse(id string, text []byte) (packfile.Header, []packfile.Problem) {
	var h packfile.Header
	if err := yaml.Unmarshal(text, &h); err != nil || h.Version < 1 {
		return h, refuse(packfile.File, "form", "bad")
	}
	h.ID = id
	return h, nil
}

func fakeRead(id string, files map[string][]byte, _ bool) (packfile.Pack, []packfile.Problem) {
	h, bad := fakeParse(id, files[packfile.File])
	if id == "" && h.App != nil {
		h.ID = workspace.AppSlug(h.App.Package)
	}
	for at := range files {
		if rest, ok := strings.CutPrefix(at, "files/server/"); ok && id == "" {
			h.ID, _, _ = strings.Cut(rest, "/")
		}
	}
	if bad != nil {
		return packfile.Pack{Header: h}, bad
	}
	sum := sha256.New()
	for _, at := range slices.Sorted(maps.Keys(files)) {
		_, _ = fmt.Fprintf(sum, "%s %d\n%s", at, len(files[at]), files[at])
	}
	return packfile.Pack{Header: h, Files: files, Digest: hex.EncodeToString(sum.Sum(nil))}, nil
}

func fakeWithdrawn(text []byte) ([]packfile.Withdrawal, []packfile.Problem) {
	var out []packfile.Withdrawal
	if err := yaml.Unmarshal(text, &out); err != nil {
		return nil, refuse(packfile.WithdrawnFile, "form", "bad")
	}
	return out, nil
}

type bench struct {
	*Service
	secrets *secretsmemory.Store
	now     atomic.Int64
	told    atomic.Int64
	o       Options
}

func newBench(t testing.TB, change func(*Options)) *bench {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	b := &bench{secrets: secretsmemory.New()}
	b.now.Store(1_800_000_000)
	b.o = Options{
		Store: st, Secrets: b.secrets, Folder: filepath.Join(t.TempDir(), "sources"), Version: "1.0.0",
		Now:       func() time.Time { return time.Unix(b.now.Load(), 0) },
		community: "https://127.0.0.1:1/community", first: fstest.MapFS{},
		net:  network{allow: func(typed bool, a netip.Addr) bool { return typed && a.IsLoopback() }, idle: 20 * time.Second},
		read: fakeRead, withdrawn: fakeWithdrawn,
	}
	if change != nil {
		change(&b.o)
	}
	b.restart()
	return b
}

func (b *bench) restart() {
	b.Service = New(b.o)
	b.OnNew(func(context.Context, string) { b.told.Add(1) })
}

func (b *bench) later(d time.Duration) { b.now.Add(int64(d / time.Second)) }

func (b *bench) ids(t testing.TB, source string) []string {
	t.Helper()
	list, err := b.Packs(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, l := range list {
		if l.Source != source {
			continue
		}
		words := []string{fmt.Sprintf("%s@%d", l.Header.ID, l.Header.Version)}
		for _, p := range l.Problems {
			words = append(words, p.Code)
		}
		out = append(out, strings.Join(words, " "))
	}
	return out
}

func (b *bench) addWeb(t testing.TB, w *web, name string) Source {
	t.Helper()
	s, err := b.Add(t.Context(), Add{Name: "Mine", Address: w.URL + "/" + name, Access: Public})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (b *bench) addKey(t testing.TB, h *sshHost, name string) Source {
	t.Helper()
	s, err := b.Add(t.Context(), Add{Name: "Mine", Address: h.address(name), Access: Key})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (b *bench) look(t testing.TB, id string) Source {
	t.Helper()
	s, err := b.Look(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func trusting(w *web) func(*Options) { return func(o *Options) { o.net.roots = w.roots() } }

func same(t testing.TB, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func texts(m map[string][]byte) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		out[k] = string(bytes.Clone(v))
	}
	return out
}
