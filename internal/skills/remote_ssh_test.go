package skills_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/scripthost"
	secretsmemory "github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

type sshServer struct {
	ln      net.Listener
	bare    string
	stall   string
	stderr  string
	auth    atomic.Value
	command atomic.Value

	reached   chan struct{}
	reachOnce sync.Once
	closed    chan struct{}
	closeOnce sync.Once
	gate      chan struct{}
	release   chan struct{}
	conns     sync.WaitGroup
}

func newSSHServer(t *testing.T, bare string) *sshServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &sshServer{ln: ln, bare: bare, reached: make(chan struct{}), closed: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(func() {
		close(s.release)
		_ = ln.Close()
		s.conns.Wait()
	})
	return s
}

func (s *sshServer) start() {
	s.conns.Go(func() {
		for {
			c, err := s.ln.Accept()
			if err != nil {
				return
			}
			s.conns.Go(func() { s.serve(c) })
		}
	})
}

func (s *sshServer) url() string { return "ssh://git@" + s.ln.Addr().String() + "/team/skills.git" }

func (s *sshServer) reach() { s.reachOnce.Do(func() { close(s.reached) }) }
func (s *sshServer) gone()  { s.closeOnce.Do(func() { close(s.closed) }) }

func (s *sshServer) at(phase string) {
	if s.stall == phase {
		s.reach()
		<-s.release
	}
}

type watchedConn struct {
	net.Conn
	gone func()
}

func (w *watchedConn) Read(p []byte) (int, error) {
	n, err := w.Conn.Read(p)
	if err != nil {
		w.gone()
	}
	return n, err
}

func (s *sshServer) serve(raw net.Conn) {
	defer func() { _ = raw.Close() }()
	if s.stall == "banner" || s.stall == "key exchange" {
		if s.stall == "key exchange" {
			_, _ = io.WriteString(raw, "SSH-2.0-tarpit\r\n")
		}
		s.reach()
		_, _ = io.Copy(io.Discard, raw)
		s.gone()
		return
	}
	_, priv, err := ed25519.GenerateKey(seeded(77))
	if err != nil {
		return
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		return
	}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		s.at("auth")
		if want := s.auth.Load(); want != nil && want != strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))+" popcan-skills" {
			return nil, errors.New("unknown key")
		}
		return nil, nil
	}}
	cfg.AddHostKey(signer)
	_, chans, reqs, err := ssh.NewServerConn(&watchedConn{Conn: raw, gone: s.gone}, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		s.at("channel")
		ch, creqs, err := nc.Accept()
		if err != nil {
			return
		}
		req := <-creqs
		if req == nil {
			return
		}
		s.command.Store(string(req.Payload[4:]))
		s.at("exec")
		_ = req.Reply(true, nil)
		go ssh.DiscardRequests(creqs)
		s.session(ch)
		_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
		_ = ch.Close()
	}
}

func (s *sshServer) session(ch ssh.Channel) {
	s.at("refs")
	if s.stderr != "" {
		_, _ = io.WriteString(ch.Stderr(), s.stderr)
		return
	}
	var out io.Writer = ch
	switch s.stall {
	case "half a ref line":
		_, _ = io.WriteString(ch, "00a00123")
		s.at(s.stall)
	case "report":
		out = writerFunc(func(p []byte) (int, error) {
			if bytes.Contains(p, []byte("unpack")) {
				s.at("report")
			}
			return ch.Write(p)
		})
	}
	_ = serveReceivePack(s.bare, ch, out, func() {
		s.at("pack")
		if s.gate != nil {
			s.reach()
			<-s.gate
		}
	})
}

type writerFunc func(p []byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

type sshEnv struct {
	repo *skills.Repo
	rm   *skills.Remote
	srv  *sshServer
	env  remoteEnv
}

func openQueries(t testing.TB) *db.Queries {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st.Q
}

func newSSHEnv(t *testing.T, q *db.Queries, timeout time.Duration, setup func(*sshServer)) sshEnv {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "mirror.git")
	if _, err := git.PlainInit(bare, true); err != nil {
		t.Fatal(err)
	}
	srv := newSSHServer(t, bare)
	if setup != nil {
		setup(srv)
	}
	srv.start()
	if err := q.DeleteSkillRemote(t.Context()); err != nil {
		t.Fatal(err)
	}
	repo, err := skills.OpenRepo(filepath.Join(t.TempDir(), "skills"), clock)
	if err != nil {
		t.Fatal(err)
	}
	rm := skills.NewRemote(skills.RemoteOptions{Repo: repo, Q: q, Secrets: secretsmemory.New(), Transport: skills.SSHTransport{}, Now: clock, Timeout: timeout})
	if _, err := rm.Configure(t.Context(), srv.url(), ""); err != nil {
		t.Fatal(err)
	}
	return sshEnv{repo: repo, rm: rm, srv: srv, env: remoteEnv{repo: repo, rm: rm, bare: bare}}
}

func (e sshEnv) push(ctx context.Context) <-chan error {
	done := make(chan error, 1)
	go func() {
		_, err := e.rm.Push(ctx)
		done <- err
	}()
	return done
}

func wait[T any](t *testing.T, what string, ch <-chan T) T {
	t.Helper()
	v, _ := within(t, what, func() (T, error) { return <-ch, nil })
	return v
}

func saveNoise(t *testing.T, r *skills.Repo) {
	t.Helper()
	src := seeded(3)
	for _, slug := range []string{"noise-a", "noise-b"} {
		files := scripthost.Files{"index.ts": "export const v = 1"}
		for i := range 3 {
			b := make([]byte, skills.MaxFileBytes)
			if _, err := io.ReadFull(src, b); err != nil {
				t.Fatal(err)
			}
			files["noise"+strconv.Itoa(i)+".json"] = string(b)
		}
		if _, err := r.Save(slug, files, "noise", "Owner"); err != nil {
			t.Fatal(err)
		}
	}
}

var stallPhases = []string{"banner", "key exchange", "auth", "channel", "exec", "refs", "half a ref line", "pack", "report"}

func TestPushTimesOutInEveryPhase(t *testing.T) {
	t.Parallel()
	q := openQueries(t)
	for _, phase := range stallPhases {
		t.Run(phase, func(t *testing.T) {
			e := newSSHEnv(t, q, 700*time.Millisecond, func(s *sshServer) { s.stall = phase })
			saveNoise(t, e.repo)
			if err := wait(t, "the push", e.push(t.Context())); !errors.Is(err, skills.ErrRemoteTimeout) {
				t.Fatal(err)
			}
			if st, err := e.rm.Get(t.Context()); err != nil || st.LastError != skills.PushErrTimeout || st.LastPushed != "" || st.HostKeyFingerprint != "" {
				t.Fatal(st, err)
			}
			wait(t, "closing the connection", e.srv.closed)
		})
	}
}

func TestPushStalledInEveryPhaseBlocksNothingAndCancels(t *testing.T) {
	t.Parallel()
	q := openQueries(t)
	for _, phase := range stallPhases {
		t.Run(phase, func(t *testing.T) {
			e := newSSHEnv(t, q, time.Hour, func(s *sshServer) { s.stall = phase })
			saveNoise(t, e.repo)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := e.push(ctx)
			wait(t, "reaching the phase", e.srv.reached)
			if _, err := within(t, "a save", func() (string, error) { return e.env.save(t, 1), nil }); err != nil {
				t.Fatal(err)
			}
			if _, err := within(t, "the state", func() (skills.RemoteState, error) { return e.rm.Get(t.Context()) }); err != nil {
				t.Fatal(err)
			}
			if _, err := within(t, "a second push", func() (skills.RemoteState, error) { return e.rm.Push(t.Context()) }); !errors.Is(err, skills.ErrPushRunning) {
				t.Fatal(err)
			}
			cancel()
			if err := wait(t, "the cancelled push", done); !errors.Is(err, skills.ErrRemoteFailed) {
				t.Fatal(err)
			}
			wait(t, "closing the connection", e.srv.closed)
		})
	}
}

func TestPushOverSSHRecordsTheCommitItPushed(t *testing.T) {
	t.Parallel()
	e := newSSHEnv(t, openQueries(t), time.Minute, func(s *sshServer) { s.gate = make(chan struct{}) })
	st, err := e.rm.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	e.srv.auth.Store(st.PublicKey)
	saveNoise(t, e.repo)
	v1 := e.env.save(t, 1)
	done := e.push(t.Context())
	wait(t, "the advertisement", e.srv.reached)
	v2 := e.env.save(t, 2)
	saved := make(chan struct{})
	go func() {
		defer close(saved)
		for i := range 20 {
			_, _ = e.repo.Save("other", scripthost.Files{"index.ts": "export const n = " + strconv.Itoa(i)}, "n", "Owner")
		}
	}()
	close(e.srv.gate)
	if err := wait(t, "the push", done); err != nil {
		t.Fatal(err)
	}
	wait(t, "the saves", saved)
	st, err = e.rm.Get(t.Context())
	if err != nil || st.LastPushed != v1 || st.Ahead != 21 || st.HostKeyFingerprint == "" || e.env.remoteHead(t, "main") != v1 {
		t.Fatal(st, err, v2)
	}
	if cmd := e.srv.command.Load(); cmd != "git-receive-pack '/team/skills.git'" {
		t.Fatal(cmd)
	}
	if err := wait(t, "the second push", e.push(t.Context())); err != nil {
		t.Fatal(err)
	}
	mirror, err := git.PlainOpen(e.env.bare)
	if err != nil {
		t.Fatal(err)
	}
	c, err := mirror.CommitObject(plumbing.NewHash(e.env.remoteHead(t, "main")))
	if err != nil {
		t.Fatal(err)
	}
	tree, err := c.Tree()
	if err != nil {
		t.Fatal(err)
	}
	files := 0
	if err := tree.Files().ForEach(func(f *object.File) error {
		files++
		_, err := f.Contents()
		return err
	}); err != nil || files != 11 {
		t.Fatal("the mirror misses objects", files, err)
	}
	if st, err = e.rm.Get(t.Context()); err != nil || st.Ahead != 0 || st.LastPushed != e.env.remoteHead(t, "main") {
		t.Fatal(st, err)
	}
	if err := wait(t, "a push with nothing new", e.push(t.Context())); err != nil {
		t.Fatal(err)
	}
}

func TestPushOverSSHFailures(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		setup func(*sshServer)
		want  error
	}{
		"key not registered": {func(s *sshServer) { s.auth.Store("ssh-ed25519 another popcan-skills") }, skills.ErrRemoteAuth},
		"no repository":      {func(s *sshServer) { s.stderr = "ERROR: Repository not found.\n" }, skills.ErrRemoteNotFound},
		"endless stderr":     {func(s *sshServer) { s.stderr = strings.Repeat("noise\n", 1<<20) }, skills.ErrRemoteFailed},
		"nobody listens":     {func(s *sshServer) { _ = s.ln.Close() }, skills.ErrRemoteUnreachable},
	}
	q := openQueries(t)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newSSHEnv(t, q, time.Minute, c.setup)
			e.env.save(t, 1)
			if err := wait(t, "the push", e.push(t.Context())); !errors.Is(err, c.want) {
				t.Fatal(err)
			}
			if st, err := e.rm.Get(t.Context()); err != nil || st.LastPushed != "" || st.HostKeyFingerprint != "" || st.LastError == "" {
				t.Fatal(st, err)
			}
		})
	}
}

func remoteChanges(rm *skills.Remote) map[string]func(context.Context) error {
	return map[string]func(context.Context) error{
		"configure": func(ctx context.Context) error {
			_, err := rm.Configure(ctx, "git@git.example.org:team/other.git", "backup")
			return err
		},
		"rotate": func(ctx context.Context) error { _, err := rm.RotateKey(ctx); return err },
		"reset":  func(ctx context.Context) error { _, err := rm.ResetHostKey(ctx); return err },
		"delete": func(ctx context.Context) error { return rm.Delete(ctx) },
	}
}

func TestChangesDuringAPushWinOverIt(t *testing.T) {
	t.Parallel()
	q := openQueries(t)
	for _, name := range []string{"configure", "rotate", "reset", "delete"} {
		t.Run(name+" while stalled", func(t *testing.T) {
			e := newSSHEnv(t, q, time.Hour, func(s *sshServer) { s.stall = "refs" })
			e.env.save(t, 1)
			done := e.push(t.Context())
			wait(t, "the stall", e.srv.reached)
			if _, err := within(t, name, func() (struct{}, error) { return struct{}{}, remoteChanges(e.rm)[name](t.Context()) }); err != nil {
				t.Fatal(err)
			}
			changed, err := e.rm.Get(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if err := wait(t, "the superseded push", done); !errors.Is(err, skills.ErrRemoteChanged) {
				t.Fatal(err)
			}
			wait(t, "closing the connection", e.srv.closed)
			if after, err := e.rm.Get(t.Context()); err != nil || after != changed {
				t.Fatal("the superseded push wrote its result", after, err)
			}
		})
		t.Run(name+" after the transfer", func(t *testing.T) {
			if err := q.DeleteSkillRemote(t.Context()); err != nil {
				t.Fatal(err)
			}
			e := newRemoteEnvWith(t, q)
			if _, err := e.rm.Configure(t.Context(), "git@git.example.com:team/skills.git", ""); err != nil {
				t.Fatal(err)
			}
			v1 := e.save(t, 1)
			var changed skills.RemoteState
			e.tr.onClose = func() {
				if err := remoteChanges(e.rm)[name](t.Context()); err != nil {
					t.Error(err)
				}
				changed, _ = e.rm.Get(t.Context())
			}
			if _, err := e.rm.Push(t.Context()); !errors.Is(err, skills.ErrRemoteChanged) {
				t.Fatal(err)
			}
			if e.remoteHead(t, "main") != v1 {
				t.Fatal("the transfer had not finished")
			}
			if after, err := e.rm.Get(t.Context()); err != nil || after != changed || after.HostKeyFingerprint != "" || after.LastPushed != "" {
				t.Fatal("the superseded push wrote its result", after, err)
			}
			if name == "delete" {
				return
			}
			e.tr.onClose = nil
			if st, err := e.rm.Push(t.Context()); err != nil || st.LastPushed != v1 {
				t.Fatal("a push after the change failed", st, err)
			}
		})
	}
}

type scriptedTransport struct{ reply []byte }

func (s scriptedTransport) Dial(context.Context, skills.Target, []byte, skills.HostKeyFunc) (skills.Conn, error) {
	return &pipeConn{Reader: bytes.NewReader(s.reply), WriteCloser: discard{io.Discard}}, nil
}

type discard struct{ io.Writer }

func (discard) Close() error { return nil }

func pkt(s string) string {
	const hex = "0123456789abcdef"
	n := len(s) + 4
	return string([]byte{hex[n>>12&15], hex[n>>8&15], hex[n>>4&15], hex[n&15]}) + s
}

const zeroID = "0000000000000000000000000000000000000000"

var noRefs = pkt(zeroID+" capabilities^{}\x00report-status ofs-delta\n") + "0000"

func scriptedPush(t *testing.T, q *db.Queries, reply []byte) error {
	t.Helper()
	if err := q.DeleteSkillRemote(t.Context()); err != nil {
		t.Fatal(err)
	}
	repo := skills.MemoryRepo(clock)
	if _, err := repo.Save("demo", scripthost.Files{"index.ts": "export const v = 1"}, "v1", "Owner"); err != nil {
		t.Fatal(err)
	}
	rm := skills.NewRemote(skills.RemoteOptions{Repo: repo, Q: q, Secrets: secretsmemory.New(), Transport: scriptedTransport{reply}, Now: clock, Rand: seeded(1)})
	if _, err := rm.Configure(t.Context(), "git@git.example.com:team/skills.git", ""); err != nil {
		t.Fatal(err)
	}
	_, perr := rm.Push(t.Context())
	state, err := rm.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if (perr == nil) != (state.LastPushed != "") {
		t.Fatal("the recorded commit disagrees with the result")
	}
	return perr
}

func TestPushNeedsAReportForItsBranch(t *testing.T) {
	t.Parallel()
	head := strings.Repeat("1", 40)
	cases := map[string]struct {
		reply string
		want  error
	}{
		"accepted":             {noRefs + pkt("unpack ok\n") + pkt("ok refs/heads/main\n") + "0000", nil},
		"no status":            {noRefs + pkt("unpack ok\n") + "0000", skills.ErrRemoteFailed},
		"another branch":       {noRefs + pkt("unpack ok\n") + pkt("ok refs/heads/other\n") + "0000", skills.ErrRemoteFailed},
		"unpack failed":        {noRefs + pkt("unpack disk full\n") + pkt("ok refs/heads/main\n") + "0000", skills.ErrRemoteFailed},
		"declined by a hook":   {noRefs + pkt("unpack ok\n") + pkt("ng refs/heads/main hook declined\n") + "0000", skills.ErrRemoteFailed},
		"moved meanwhile":      {noRefs + pkt("unpack ok\n") + pkt("ng refs/heads/main non-fast-forward\n") + "0000", skills.ErrRemoteRejected},
		"truncated report":     {noRefs + pkt("unpack ok\n") + pkt("ok refs/heads/main\n"), skills.ErrRemoteFailed},
		"no report":            {noRefs, skills.ErrRemoteFailed},
		"no report capability": {pkt(zeroID+" capabilities^{}\x00ofs-delta\n") + "0000", skills.ErrRemoteFailed},
		"unknown commits":      {pkt(head+" refs/heads/main\x00report-status\n") + "0000", skills.ErrRemoteRejected},
		"error line":           {pkt("ERR access denied or repository not exported: /team/skills.git"), skills.ErrRemoteNotFound},
		"empty":                {"", skills.ErrRemoteFailed},
	}
	q := openQueries(t)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if err := scriptedPush(t, q, []byte(c.reply)); !errors.Is(err, c.want) {
				t.Fatal(err)
			}
		})
	}
}

func FuzzPushReply(f *testing.F) {
	f.Add([]byte(noRefs + pkt("unpack ok\n") + pkt("ok refs/heads/main\n") + "0000"))
	f.Add([]byte(pkt(strings.Repeat("1", 40)+" refs/heads/main\x00report-status agent=x symref=HEAD:refs/heads/main\n") + pkt("shallow "+strings.Repeat("2", 40)) + "0000"))
	f.Add([]byte("0000"))
	f.Add([]byte("ffff"))
	q := openQueries(f)
	f.Fuzz(func(t *testing.T, reply []byte) {
		if err := scriptedPush(t, q, reply); err == nil && !bytes.Contains(reply, []byte("ok refs/heads/main")) {
			t.Fatal("a push without a report was recorded")
		}
	})
}
