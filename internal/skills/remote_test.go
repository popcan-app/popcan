package skills_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	mrand "math/rand/v2"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/go-git/go-billy/v5/memfs"
	"github.com/go-git/go-billy/v5/util"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	"github.com/go-git/go-git/v5/plumbing/transport/server"
	"github.com/go-git/go-git/v5/storage/memory"
	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/secrets"
	secretsmemory "github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

var inProcessFile sync.Once

func useInProcessFileTransport() {
	inProcessFile.Do(func() { client.InstallProtocol("file", server.DefaultServer) })
}

func seeded(seed byte) io.Reader { return mrand.NewChaCha8([32]byte{seed}) }

func hostKey(t *testing.T, seed byte) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(seeded(seed))
	if err != nil {
		t.Fatal(err)
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

type fileTransport struct {
	mu      sync.Mutex
	dir     string
	host    ssh.PublicKey
	keys    []string
	targets []skills.Target
	onClose func()
}

func (f *fileTransport) Dial(ctx context.Context, t skills.Target, key []byte, check skills.HostKeyFunc) (skills.Conn, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keys = append(f.keys, string(key))
	f.targets = append(f.targets, t)
	if err := check(f.host); err != nil {
		return nil, err
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	stop := func() {
		_ = inR.CloseWithError(io.EOF)
		_ = inW.Close()
		_ = outR.Close()
		_ = outW.Close()
	}
	go func() {
		_ = serveReceivePack(f.dir, inR, outW, nil)
		_ = outW.Close()
		_ = inR.CloseWithError(io.EOF)
	}()
	context.AfterFunc(ctx, stop)
	return &pipeConn{Reader: outR, WriteCloser: inW, close: func() {
		stop()
		if f.onClose != nil {
			f.onClose()
		}
	}}, nil
}

type pipeConn struct {
	io.Reader
	io.WriteCloser
	close func()
}

func (c *pipeConn) CloseWrite() error { return c.WriteCloser.Close() }
func (c *pipeConn) Stderr() string    { return "" }
func (c *pipeConn) Close() error {
	if c.close != nil {
		c.close()
	}
	return nil
}

func serveReceivePack(dir string, in io.Reader, out io.Writer, advertised func()) error {
	ep, err := transport.NewEndpoint(dir)
	if err != nil {
		return err
	}
	s, err := server.DefaultServer.NewReceivePackSession(ep, nil)
	if err != nil {
		return err
	}
	adv, err := s.AdvertisedReferences()
	if err != nil {
		return err
	}
	if err := adv.Encode(out); err != nil {
		return err
	}
	if advertised != nil {
		advertised()
	}
	req := packp.NewReferenceUpdateRequest()
	if err := req.Decode(io.NopCloser(in)); err != nil {
		return err
	}
	report, _ := s.ReceivePack(context.Background(), req)
	return report.Encode(out)
}

func TestParseRemoteURL(t *testing.T) {
	t.Parallel()
	good := map[string]string{
		"git@git.example.com:team/skills.git":            "git@git.example.com:team/skills.git",
		"deploy@nas.test:repos/skills.git":               "deploy@nas.test:repos/skills.git",
		"git@192.0.2.10:/srv/git/skills.git":             "git@192.0.2.10:/srv/git/skills.git",
		"ssh://git@git.example.com/team/skills.git":      "ssh://git@git.example.com:22/team/skills.git",
		"ssh://git@git.example.com:2222/srv/skills.git":  "ssh://git@git.example.com:2222/srv/skills.git",
		"ssh://git@[2001:db8::1]/team/skills.git":        "ssh://git@[2001:db8::1]:22/team/skills.git",
		"ssh://git@git.example.com/~/skills.git":         "ssh://git@git.example.com:22/~/skills.git",
		"ssh://git@10.0.0.2:22/home/git/skills.git":      "ssh://git@10.0.0.2:22/home/git/skills.git",
		"git_user.1@git.example.org:team.a/skills-1.git": "git_user.1@git.example.org:team.a/skills-1.git",
	}
	for in, want := range good {
		got, err := skills.ParseRemoteURL(in)
		if err != nil || got.Endpoint() != want {
			t.Errorf("%q: %q %v", in, got.Endpoint(), err)
		}
	}
	bad := []string{
		"",
		"https://git.example.com/team/skills.git",
		"http://git.example.com/team/skills.git",
		"https://user:token@git.example.com/team/skills.git",
		"git://git.example.com/team/skills.git",
		"file:///srv/git/skills.git",
		"/srv/git/skills.git",
		"./skills.git",
		"ext::ssh -oProxyCommand=touch% git.example.com %S team/skills.git",
		"ext::sh",
		"ext::git@git.example.com:team/skills.git",
		"-oProxyCommand=touch@git.example.com:team/skills.git",
		"git@-oProxyCommand=touch:team/skills.git",
		"ssh://-oProxyCommand=touch@git.example.com/team/skills.git",
		"ssh://git@-oProxyCommand=touch/team/skills.git",
		"ssh://git@git.example.com/-oProxyCommand=touch/skills.git",
		"git@git.example.com:-u/skills.git",
		"git@git.example.com:team/--upload-pack=touch",
		"ssh://git:hunter2@git.example.com/team/skills.git",
		"ssh://:hunter2@git.example.com/team/skills.git",
		"ssh://git.example.com/team/skills.git",
		"git.example.com:team/skills.git",
		"git@git.example.com:team/skills.git\nProxyCommand touch",
		"git@git.example.com:team/skills.git\r",
		"git@git.example.com:team/skills.git\x00",
		"git@git.example.com:team/ skills.git",
		"git@gït.example.com:team/skills.git",
		"git@git.example.com:skills.git",
		"git@git.example.com:22/skills.git",
		"git@[2001:db8::1]:team/skills.git",
		"ssh://git@git.example.com/team/../skills.git",
		"ssh://git@git.example.com//team/skills.git",
		"ssh://git@git.example.com:0/team/skills.git",
		"ssh://git@git.example.com:99999/team/skills.git",
		"ssh://git@git.example.com:022/team/skills.git",
		"ssh://git@git.example.com/team/skills.git?upload-pack=touch",
		"ssh://git@git.example.com/team/skills.git#main",
		"ssh://git@git.example.com/team%2fskills.git",
		"ssh://git@git%2eexample.com/team/skills.git",
		"ssh://git@fe80::1%25eth0/team/skills.git",
		"ssh://git@[fe80::1%25eth0]/team/skills.git",
		"ssh://git@git.example.com",
		"ssh://git@git.example.com/team\\skills.git",
		"git@git.example.com:team/skills.git;touch",
		"git@git.example.com:$(touch)/skills.git",
		"git@" + strings.Repeat("a", 64) + ".example.com:team/skills.git",
		"git@git.example.com:team/" + strings.Repeat("s", 260) + ".git",
		"git@git-.example.com:team/skills.git",
	}
	for _, in := range bad {
		if got, err := skills.ParseRemoteURL(in); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("%q accepted as %q", in, got.Endpoint())
		} else if strings.Contains(err.Error(), "touch") || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%q: the error echoes the input", in)
		}
	}
}

func FuzzParseRemoteURL(f *testing.F) {
	for _, s := range []string{"git@git.example.com:team/skills.git", "ssh://git@[2001:db8::1]:2222/a/b.git", "ext::sh -c x", "ssh://a:b@c/d"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		tg, err := skills.ParseRemoteURL(s)
		if err != nil {
			return
		}
		ep, err := transport.NewEndpoint(tg.Endpoint())
		if err != nil || ep.Protocol != "ssh" || ep.Password != "" || strings.HasPrefix(tg.Host, "-") || strings.HasPrefix(tg.User, "-") {
			t.Fatalf("%q accepted as %q", s, tg.Endpoint())
		}
		again, err := skills.ParseRemoteURL(tg.Endpoint())
		if err != nil || again.Endpoint() != tg.Endpoint() {
			t.Fatalf("%q does not round-trip", s)
		}
	})
}

func TestValidBranch(t *testing.T) {
	t.Parallel()
	for _, b := range []string{"main", "mirror/skills", "release-1.2", "a_b"} {
		if !skills.ValidBranch(b) {
			t.Errorf("%q refused", b)
		}
	}
	for _, b := range []string{"", "-f", "/main", "main/", ".hidden", "a..b", "a//b", "a/.b", "main.lock", "HEAD", "a b", "a:b", "+main", "a@{1}", "a~1", "a^", "a\nb", strings.Repeat("b", 101)} {
		if skills.ValidBranch(b) {
			t.Errorf("%q accepted", b)
		}
	}
}

func TestCheckHostKey(t *testing.T) {
	t.Parallel()
	a, b := hostKey(t, 1), hostKey(t, 2)
	fp, err := skills.CheckHostKey("", a)
	if err != nil || fp != ssh.FingerprintSHA256(a) || !strings.HasPrefix(fp, "SHA256:") {
		t.Fatal(fp, err)
	}
	if got, err := skills.CheckHostKey(fp, a); err != nil || got != fp {
		t.Fatal(got, err)
	}
	if _, err := skills.CheckHostKey(fp, b); !errors.Is(err, skills.ErrHostKeyChanged) {
		t.Fatal("a changed host key was accepted")
	}
	if _, err := skills.CheckHostKey(fp, nil); !errors.Is(err, skills.ErrHostKeyChanged) {
		t.Fatal("a missing host key was accepted")
	}
}

func TestGenerateDeployKey(t *testing.T) {
	t.Parallel()
	priv, line, err := skills.GenerateDeployKey(seeded(9))
	if err != nil {
		t.Fatal(err)
	}
	pub, comment, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil || pub.Type() != ssh.KeyAlgoED25519 || comment != "popcan-skills" || strings.Contains(line, "\n") {
		t.Fatal(line, err)
	}
	signer, err := ssh.ParsePrivateKey([]byte(priv))
	if err != nil || !bytes.Equal(signer.PublicKey().Marshal(), pub.Marshal()) {
		t.Fatal("private and public key do not match")
	}
	if _, _, err := skills.GenerateDeployKey(io.LimitReader(seeded(0), 3)); err == nil {
		t.Fatal("a short random source was accepted")
	}
}

func samePair(t *testing.T, priv, authorized string) bool {
	t.Helper()
	signer, err := ssh.ParsePrivateKey([]byte(priv))
	if err != nil {
		t.Fatal(err)
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(authorized))
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(signer.PublicKey().Marshal(), pub.Marshal())
}

type remoteEnv struct {
	repo    *skills.Repo
	svc     *skills.Service
	rm      *skills.Remote
	q       *db.Queries
	secrets *secretsmemory.Store
	tr      *fileTransport
	bare    string
}

func newRemoteEnv(t *testing.T) remoteEnv {
	t.Helper()
	useInProcessFileTransport()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return newRemoteEnvWith(t, st.Q)
}

func newRemoteEnvWith(t *testing.T, q *db.Queries) remoteEnv {
	t.Helper()
	useInProcessFileTransport()
	bare := filepath.Join(t.TempDir(), "mirror.git")
	if _, err := git.PlainInit(bare, true); err != nil {
		t.Fatal(err)
	}
	repo := skills.MemoryRepo(clock)
	sec := secretsmemory.New()
	tr := &fileTransport{dir: bare, host: hostKey(t, 1)}
	rm := skills.NewRemote(skills.RemoteOptions{Repo: repo, Q: q, Secrets: sec, Transport: tr, Now: clock})
	svc := skills.New(repo, q, runnertest.New(t), skills.Deps{}, clock)
	svc.SetRemote(rm)
	return remoteEnv{repo: repo, svc: svc, rm: rm, q: q, secrets: sec, tr: tr, bare: bare}
}

func (e remoteEnv) save(t *testing.T, n int) string {
	t.Helper()
	h, err := e.repo.Save("demo", map[string]string{"index.ts": "export const v = " + strconv.Itoa(n)}, "v"+strconv.Itoa(n), "Owner")
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func (e remoteEnv) remoteHead(t *testing.T, branch string) string {
	t.Helper()
	r, err := git.PlainOpen(e.bare)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := r.Reference(plumbing.NewBranchReferenceName(branch), true)
	if err != nil {
		return ""
	}
	return ref.Hash().String()
}

func TestRemotePush(t *testing.T) {
	t.Parallel()
	e := newRemoteEnv(t)
	ctx := t.Context()
	if _, err := e.rm.Push(ctx); !errors.Is(err, skills.ErrRemoteNotConfigured) {
		t.Fatal(err)
	}
	if _, err := e.rm.RotateKey(ctx); !errors.Is(err, skills.ErrRemoteNotConfigured) {
		t.Fatal(err)
	}
	if _, err := e.rm.Configure(ctx, "https://git.example.com/team/skills.git", ""); !errors.Is(err, skills.ErrInvalid) {
		t.Fatal("https accepted")
	}
	if _, err := e.rm.Configure(ctx, "git@git.example.com:team/skills.git", "-f"); !errors.Is(err, skills.ErrInvalid) {
		t.Fatal("bad branch accepted")
	}
	st, err := e.rm.Configure(ctx, "git@git.example.com:team/skills.git", "")
	if err != nil || !st.Configured || st.Branch != "main" || !strings.HasPrefix(st.PublicKey, "ssh-ed25519 ") || st.HostKeyFingerprint != "" {
		t.Fatal(st, err)
	}
	if _, err := e.rm.Push(ctx); !errors.Is(err, skills.ErrNothingToPush) {
		t.Fatal(err)
	}
	v1 := e.save(t, 1)
	if st, _ = e.rm.Get(ctx); st.Ahead != 1 || st.LastPushed != "" {
		t.Fatal(st)
	}
	st, err = e.rm.Push(ctx)
	if err != nil || st.LastPushed != v1 || st.Ahead != 0 || st.LastPushedAt != clock().Unix() || st.LastError != "" {
		t.Fatal(st, err)
	}
	if st.HostKeyFingerprint != ssh.FingerprintSHA256(e.tr.host) {
		t.Fatal("the host key was not trusted on first use")
	}
	if e.remoteHead(t, "main") != v1 {
		t.Fatal("main was not pushed")
	}
	if len(e.tr.targets) == 0 || e.tr.targets[0].Host != "git.example.com" || e.tr.targets[0].User != "git" {
		t.Fatal(e.tr.targets)
	}
	sealed := e.tr.keys[0]
	if !strings.Contains(sealed, "OPENSSH PRIVATE KEY") {
		t.Fatal("the transport did not get the sealed private key")
	}

	v2 := e.save(t, 2)
	if st, _ = e.rm.Get(ctx); st.Ahead != 1 {
		t.Fatal(st)
	}
	hist, err := e.repo.History("demo", 10)
	if err != nil {
		t.Fatal(err)
	}
	stat, _ := e.rm.Status(ctx)
	if stat.Ahead != 1 || stat.Branch != "main" || !stat.Configured {
		t.Fatal(stat)
	}
	assertPushed(t, e, hist, map[string]bool{v2: false, v1: true})
	if st, err = e.rm.Push(ctx); err != nil || st.LastPushed != v2 || e.remoteHead(t, "main") != v2 {
		t.Fatal(st, err)
	}
	if st, err = e.rm.Push(ctx); err != nil || st.LastPushed != v2 {
		t.Fatal("pushing an up-to-date branch failed", err)
	}

	e.tr.host = hostKey(t, 2)
	v3 := e.save(t, 3)
	if _, err := e.rm.Push(ctx); !errors.Is(err, skills.ErrHostKeyChanged) {
		t.Fatal("a changed host key was accepted:", err)
	}
	if st, _ = e.rm.Get(ctx); st.LastError != skills.PushErrHostKeyChanged || st.LastPushed != v2 || st.HostKeyFingerprint != ssh.FingerprintSHA256(hostKey(t, 1)) {
		t.Fatal(st)
	}
	if e.remoteHead(t, "main") != v2 {
		t.Fatal("pushed past a changed host key")
	}
	if st, err = e.rm.ResetHostKey(ctx); err != nil || st.HostKeyFingerprint != "" || st.LastError != "" {
		t.Fatal(st, err)
	}
	if st, err = e.rm.Push(ctx); err != nil || st.LastPushed != v3 || st.HostKeyFingerprint != ssh.FingerprintSHA256(e.tr.host) {
		t.Fatal(st, err)
	}

	foreign := commitOnRemote(t, e.bare)
	v4 := e.save(t, 4)
	if _, err := e.rm.Push(ctx); !errors.Is(err, skills.ErrRemoteRejected) {
		t.Fatal("a non-fast-forward push was not refused:", err)
	}
	if e.remoteHead(t, "main") != foreign {
		t.Fatal("the remote branch was overwritten")
	}
	if st, _ = e.rm.Get(ctx); st.LastError != skills.PushErrRejected || st.LastPushed != v3 || st.Ahead != 1 {
		t.Fatal(st)
	}
	hist, _ = e.repo.History("demo", 10)
	assertPushed(t, e, hist, map[string]bool{v4: false, v3: true, v2: true, v1: true})

	if st, err = e.rm.Configure(ctx, "git@git.example.com:team/skills.git", "mirror"); err != nil || st.LastPushed != "" || st.Ahead != 4 || st.HostKeyFingerprint == "" {
		t.Fatal("changing the branch must forget what was pushed but keep the host key", st, err)
	}
	if st, err = e.rm.Push(ctx); err != nil || e.remoteHead(t, "mirror") != v4 || st.LastPushed != v4 {
		t.Fatal(st, err)
	}

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	e.save(t, 5)
	if _, err := e.rm.Push(cctx); err == nil {
		t.Fatal("a cancelled push succeeded")
	}
	if st, _ = e.rm.Get(ctx); st.LastPushed != v4 {
		t.Fatal("a cancelled push was recorded")
	}

	if st, err = e.rm.Configure(ctx, "ssh://git@git.example.org/team/skills.git", "mirror"); err != nil || st.HostKeyFingerprint != "" || st.LastPushed != "" {
		t.Fatal("a new url must forget the host key and the pushed commit", st, err)
	}
}

func commitOnRemote(t *testing.T, bare string) string {
	t.Helper()
	fs := memfs.New()
	r, err := git.Clone(memory.NewStorage(), fs, &git.CloneOptions{URL: bare, ReferenceName: plumbing.NewBranchReferenceName("main")})
	if err != nil {
		t.Fatal(err)
	}
	w, _ := r.Worktree()
	if err := util.WriteFile(fs, "other/index.ts", []byte("export const x = 1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Add("other/index.ts"); err != nil {
		t.Fatal(err)
	}
	h, err := w.Commit("elsewhere", &git.CommitOptions{Author: &object.Signature{Name: "Someone", Email: "someone@example.com", When: clock()}})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Push(&git.PushOptions{}); err != nil {
		t.Fatal(err)
	}
	return h.String()
}

func assertPushed(t *testing.T, e remoteEnv, hist []skills.Commit, want map[string]bool) {
	t.Helper()
	marked, err := e.svc.MarkPushed(t.Context(), hist)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range marked {
		if w, ok := want[c.Hash]; ok && c.Pushed != w {
			t.Errorf("commit %s pushed=%v, want %v", c.Message, c.Pushed, w)
		}
	}
}

func TestRemoteKeyRotationAndDelete(t *testing.T) {
	t.Parallel()
	e := newRemoteEnv(t)
	ctx := t.Context()
	st, err := e.rm.Configure(ctx, "git@git.example.com:team/skills.git", "main")
	if err != nil {
		t.Fatal(err)
	}
	row, err := e.q.GetSkillRemote(ctx)
	if err != nil {
		t.Fatal(err)
	}
	priv, err := e.secrets.Value(ctx, row.SecretID, "test")
	if err != nil || !strings.Contains(priv, "PRIVATE KEY") {
		t.Fatal(err)
	}
	assertNoPrivate(t, priv, st)
	again, err := e.rm.Configure(ctx, "git@git.example.com:team/other.git", "main")
	if err != nil || again.PublicKey != st.PublicKey {
		t.Fatal("reconfiguring the url replaced the key", err)
	}
	rot, err := e.rm.RotateKey(ctx)
	if err != nil || rot.PublicKey == st.PublicKey {
		t.Fatal("rotation kept the key", err)
	}
	row2, _ := e.q.GetSkillRemote(ctx)
	priv2, _ := e.secrets.Value(ctx, row2.SecretID, "test")
	if !samePair(t, priv2, rot.PublicKey) || priv2 == priv || e.secrets.Len() != 1 {
		t.Fatal("rotation did not replace the sealed key")
	}
	assertNoPrivate(t, priv2, rot)
	if err := e.rm.Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := e.secrets.Value(ctx, row2.SecretID, "test"); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatal("the deploy key outlived the remote")
	}
	if st, err := e.rm.Get(ctx); err != nil || st.Configured || st.PublicKey != "" || st.URL != "" {
		t.Fatal(st, err)
	}
	if err := e.rm.Delete(ctx); err != nil {
		t.Fatal("deleting twice failed", err)
	}
}

func assertNoPrivate(t *testing.T, priv string, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), "PRIVATE") {
		t.Fatal("a response carries a private key")
	}
	for line := range strings.SplitSeq(priv, "\n") {
		if len(line) > 16 && !strings.HasPrefix(line, "-----") && strings.Contains(string(b), line) {
			t.Fatal("a response carries part of the private key")
		}
	}
}

func TestRemoteAheadCap(t *testing.T) {
	t.Parallel()
	e := newRemoteEnv(t)
	for i := range skills.MaxAhead + 5 {
		e.save(t, i)
	}
	st, err := e.rm.Get(t.Context())
	if err != nil || st.Ahead != skills.MaxAhead {
		t.Fatal(st.Ahead, err)
	}
}

func TestRemoteAPI(t *testing.T) {
	t.Parallel()
	ae := apitest.New(t)
	e := newRemoteEnvWith(t, ae.Store.Q)
	skills.Register(ae.API, e.svc)
	skills.RegisterRemote(ae.API, e.rm)
	ae.Start()
	ownerTok := ae.Owner()
	e.save(t, 1)

	if c, b := ae.Do(http.MethodGet, "/api/v1/skills-remote", ""); c != 200 || !strings.Contains(b, `"configured":false`) || !strings.Contains(b, `"ahead":1`) {
		t.Fatal(c, b)
	}
	if c, b := ae.Do(http.MethodPost, "/api/v1/skills-remote/push", ""); c != 409 {
		t.Fatal(c, b)
	}
	for _, u := range []string{"https://git.example.com/a/b.git", "ext::sh -c touch", "ssh://git:pw@git.example.com/a/b.git", "git@-oProxyCommand=x:a/b"} {
		body, _ := json.Marshal(map[string]string{"url": u})
		if c, b := ae.Do(http.MethodPut, "/api/v1/skills-remote", string(body)); c != 422 {
			t.Fatal(u, c, b)
		}
	}
	c, b := ae.Do(http.MethodPut, "/api/v1/skills-remote", `{"url":"git@git.example.com:team/skills.git"}`)
	if c != 200 || !strings.Contains(b, `"publicKey":"ssh-ed25519 `) || !strings.Contains(b, `"branch":"main"`) {
		t.Fatal(c, b)
	}
	var responses []string
	responses = append(responses, b)
	c, b = ae.Do(http.MethodPost, "/api/v1/skills-remote/push", "")
	if c != 200 || !strings.Contains(b, `"ahead":0`) || !strings.Contains(b, `"hostKeyFingerprint":"SHA256:`) {
		t.Fatal(c, b)
	}
	responses = append(responses, b)
	c, b = ae.Do(http.MethodGet, "/api/v1/skills/demo/history", "")
	if c != 200 || !strings.Contains(b, `"pushed":true`) {
		t.Fatal(c, b)
	}
	c, b = ae.Do(http.MethodPost, "/api/v1/skills-remote/rotate-key", "")
	if c != 200 {
		t.Fatal(c, b)
	}
	responses = append(responses, b)
	e.tr.host = hostKey(t, 5)
	e.save(t, 2)
	if c, b = ae.Do(http.MethodPost, "/api/v1/skills-remote/push", ""); c != 409 || !strings.Contains(b, "hostKeyChanged") {
		t.Fatal(c, b)
	}
	responses = append(responses, b)
	if c, b = ae.Do(http.MethodPost, "/api/v1/skills-remote/reset-host-key", ""); c != 200 || !strings.Contains(b, `"hostKeyFingerprint":""`) {
		t.Fatal(c, b)
	}
	responses = append(responses, b)
	for _, r := range responses {
		if strings.Contains(r, "PRIVATE") {
			t.Fatal("a response carries the private key")
		}
	}

	_, tok, err := ae.Auth.CreateAPIToken(t.Context(), "agent", []string{"skills.*"})
	if err != nil {
		t.Fatal(err)
	}
	ae.Token = tok
	if c, b := ae.Do(http.MethodGet, "/api/v1/skills-status", ""); c != 200 || !strings.Contains(b, `"ahead":1`) || strings.Contains(b, "example.com") || strings.Contains(b, "ssh-ed25519") {
		t.Fatal(c, b)
	}
	for _, req := range [][2]string{
		{http.MethodGet, "/api/v1/skills-remote"},
		{http.MethodPut, "/api/v1/skills-remote"},
		{http.MethodDelete, "/api/v1/skills-remote"},
		{http.MethodPost, "/api/v1/skills-remote/push"},
		{http.MethodPost, "/api/v1/skills-remote/rotate-key"},
		{http.MethodPost, "/api/v1/skills-remote/reset-host-key"},
	} {
		if c, _ := ae.Do(req[0], req[1], `{"url":"git@git.example.com:evil/skills.git"}`); c != 403 {
			t.Fatalf("a token reached %s %s: %d", req[0], req[1], c)
		}
	}
	ae.Token = ownerTok
	if c, b := ae.Do(http.MethodDelete, "/api/v1/skills-remote", ""); c != 204 && c != 200 {
		t.Fatal(c, b)
	}
}
