package skills

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	MaxRemoteURL    = 256
	MaxRemoteBranch = 100
	MaxAhead        = 999
	DefaultBranch   = "main"
	PushTimeout     = 30 * time.Second

	aheadWalkCap    = MaxAhead + 1
	ancestorWalkCap = 10000
	deployKeyName   = "Skills · git deploy key"
	deployKeyReader = "Popcan skills mirror"
)

const (
	PushErrRejected       = "rejected"
	PushErrHostKeyChanged = "hostKeyChanged"
	PushErrAuth           = "auth"
	PushErrNotFound       = "notFound"
	PushErrTimeout        = "timeout"
	PushErrUnreachable    = "unreachable"
	PushErrFailed         = "failed"
)

var (
	ErrRemoteNotConfigured = errors.New("skills: no remote configured")
	ErrNothingToPush       = errors.New("skills: the repository has no commits")
	ErrRemoteRejected      = errors.New("skills: the remote has commits this server does not have; nothing was pushed")
	ErrHostKeyChanged      = errors.New("skills: the remote's host key changed")
	ErrRemoteAuth          = errors.New("skills: the remote refused the deploy key")
	ErrRemoteNotFound      = errors.New("skills: the remote repository was not found")
	ErrRemoteTimeout       = errors.New("skills: the push timed out")
	ErrRemoteUnreachable   = errors.New("skills: the remote could not be reached")
	ErrRemoteFailed        = errors.New("skills: the push failed")
	ErrSecretsUnavailable  = errors.New("skills: the secret store is unavailable")
)

type Target struct {
	SCP  bool
	User string
	Host string
	Port int
	Path string
}

func (t Target) Endpoint() string {
	if t.SCP {
		return t.User + "@" + t.Host + ":" + t.Path
	}
	host := t.Host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return "ssh://" + t.User + "@" + host + ":" + strconv.Itoa(t.Port) + t.Path
}

func ParseRemoteURL(s string) (Target, error) {
	bad := func(why string) (Target, error) { return Target{}, fmt.Errorf("%w: remote url %s", ErrInvalid, why) }
	if s == "" || len(s) > MaxRemoteURL {
		return bad("must be 1-256 bytes")
	}
	for i := range len(s) {
		if s[i] <= ' ' || s[i] >= 0x7f {
			return bad("has a space, control or non-ASCII character")
		}
	}
	var t Target
	if rest, ok := strings.CutPrefix(s, "ssh://"); ok {
		u, err := url.Parse(s)
		if err != nil || u.Opaque != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || strings.Contains(rest, "\\") {
			return bad("is not a valid ssh:// URL")
		}
		if u.User == nil {
			return bad("must name a user (ssh://git@host/path)")
		}
		if _, has := u.User.Password(); has {
			return bad("must not carry a password")
		}
		t.User = u.User.Username()
		t.Host = u.Hostname()
		t.Port = 22
		if p := u.Port(); p != "" {
			n, err := strconv.Atoi(p)
			if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != p {
				return bad("has an invalid port")
			}
			t.Port = n
		}
		if !strings.HasPrefix(u.EscapedPath(), "/") || u.EscapedPath() != u.Path {
			return bad("has an invalid path")
		}
		t.Path = u.Path
	} else {
		if strings.Contains(s, "://") || strings.Contains(s, "::") || strings.HasPrefix(s, "-") {
			return bad("must use ssh (git@host:path or ssh://git@host/path)")
		}
		user, hostPath, ok := strings.Cut(s, "@")
		if !ok {
			return bad("must name a user (git@host:path)")
		}
		host, path, ok := strings.Cut(hostPath, ":")
		if !ok || strings.ContainsAny(host, "[]") {
			return bad("must be git@host:path, or ssh://git@[address]/path for IPv6")
		}
		first, _, _ := strings.Cut(path, "/")
		if first != "" && strings.Trim(first, "0123456789") == "" {
			return bad("path must not start with digits; use ssh://host:port/path")
		}
		if !strings.Contains(strings.Trim(path, "/"), "/") && !strings.HasPrefix(path, "/") {
			return bad("needs a path with a folder, or the ssh:// form")
		}
		t = Target{SCP: true, User: user, Host: host, Port: 22, Path: path}
	}
	if !validRemoteUser(t.User) {
		return bad("has an invalid user")
	}
	if !validRemoteHost(t.Host) {
		return bad("has an invalid host")
	}
	if !validRemotePath(t.Path) {
		return bad("has an invalid path")
	}
	wantHost := t.Host
	if strings.Contains(wantHost, ":") {
		wantHost = "[" + wantHost + "]"
	}
	ep, err := transport.NewEndpoint(t.Endpoint())
	if err != nil || ep.Protocol != "ssh" || ep.User != t.User || ep.Host != wantHost || ep.Port != t.Port || ep.Password != "" {
		return bad("is not understood as ssh")
	}
	return t, nil
}

func validRemoteUser(u string) bool {
	return u != "" && len(u) <= 64 && u[0] != '-' && u[0] != '.' &&
		strings.Trim(u, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-") == ""
}

func validRemoteHost(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	if a, err := netip.ParseAddr(h); err == nil {
		return a.Zone() == ""
	}
	for label := range strings.SplitSeq(h, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' ||
			strings.Trim(label, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-") != "" {
			return false
		}
	}
	return true
}

func validRemotePath(p string) bool {
	if p == "" || len(p) > 200 || strings.Contains(p, "//") {
		return false
	}
	if strings.Trim(p, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._~/-") != "" {
		return false
	}
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "." || seg == ".." || strings.HasPrefix(seg, "-") {
			return false
		}
	}
	return true
}

func ValidBranch(b string) bool {
	if b == "" || len(b) > MaxRemoteBranch || b == "HEAD" || b[0] == '-' || b[0] == '/' || b[0] == '.' ||
		strings.HasSuffix(b, "/") || strings.HasSuffix(b, ".") || strings.HasSuffix(b, ".lock") ||
		strings.Contains(b, "..") || strings.Contains(b, "//") || strings.Contains(b, "/.") || strings.Contains(b, "@{") {
		return false
	}
	return strings.Trim(b, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._/-") == ""
}

func CheckHostKey(stored string, key ssh.PublicKey) (string, error) {
	if key == nil {
		return "", ErrHostKeyChanged
	}
	fp := ssh.FingerprintSHA256(key)
	if stored != "" && stored != fp {
		return "", ErrHostKeyChanged
	}
	return fp, nil
}

func GenerateDeployKey(r io.Reader) (private, authorized string, err error) {
	pub, priv, err := ed25519.GenerateKey(r)
	if err != nil {
		return "", "", ErrStorage
	}
	block, err := ssh.MarshalPrivateKey(priv, "popcan-skills")
	if err != nil {
		return "", "", ErrStorage
	}
	sp, err := ssh.NewPublicKey(pub)
	if err != nil {
		return "", "", ErrStorage
	}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sp))) + " popcan-skills"
	return string(pem.EncodeToMemory(block)), line, nil
}

type HostKeyFunc func(key ssh.PublicKey) error

type Transport interface {
	Prepare(t Target, privateKey []byte, hostKey HostKeyFunc) (endpoint string, auth transport.AuthMethod, err error)
}

type SSHTransport struct {
	Timeout time.Duration
}

func (s SSHTransport) Prepare(t Target, privateKey []byte, hostKey HostKeyFunc) (string, transport.AuthMethod, error) {
	signer, err := ssh.ParsePrivateKey(privateKey)
	if err != nil {
		return "", nil, ErrStorage
	}
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = PushTimeout
	}
	return t.Endpoint(), &sshAuth{user: t.User, signer: signer, hostKey: hostKey, timeout: timeout}, nil
}

type sshAuth struct {
	user    string
	signer  ssh.Signer
	hostKey HostKeyFunc
	timeout time.Duration
}

func (a *sshAuth) Name() string   { return "popcan-deploy-key" }
func (a *sshAuth) String() string { return "popcan-deploy-key" }

func (a *sshAuth) ClientConfig() (*ssh.ClientConfig, error) {
	return &ssh.ClientConfig{
		User:            a.user,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(a.signer)},
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error { return a.hostKey(k) },
		Timeout:         a.timeout,
	}, nil
}

type RemoteState struct {
	Configured         bool   `json:"configured"`
	URL                string `json:"url"`
	Branch             string `json:"branch"`
	PublicKey          string `json:"publicKey" doc:"OpenSSH authorized_keys line of the deploy key; add it to the remote with write access"`
	HostKeyFingerprint string `json:"hostKeyFingerprint" doc:"SHA256 fingerprint trusted on the first successful push; empty until then"`
	LastPushed         string `json:"lastPushed"`
	LastPushedAt       int64  `json:"lastPushedAt"`
	LastError          string `json:"lastError" doc:"Empty, or rejected, hostKeyChanged, auth, notFound, timeout, unreachable, failed"`
	Ahead              int    `json:"ahead" doc:"Commits not pushed yet, at most 999"`
}

type RemoteStatus struct {
	Configured   bool   `json:"configured"`
	Branch       string `json:"branch"`
	Ahead        int    `json:"ahead" doc:"Commits not pushed yet, at most 999"`
	LastPushedAt int64  `json:"lastPushedAt"`
	LastError    string `json:"lastError"`
}

type RemoteOptions struct {
	Repo      *Repo
	Q         *db.Queries
	Secrets   secrets.Store
	Transport Transport
	Now       func() time.Time
	Rand      io.Reader
	Timeout   time.Duration
}

type Remote struct {
	mu        sync.Mutex
	repo      *Repo
	q         *db.Queries
	secrets   secrets.Store
	transport Transport
	now       func() time.Time
	rand      io.Reader
	timeout   time.Duration
}

func NewRemote(o RemoteOptions) *Remote {
	if o.Rand == nil {
		o.Rand = rand.Reader
	}
	if o.Timeout <= 0 {
		o.Timeout = PushTimeout
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Remote{repo: o.Repo, q: o.Q, secrets: o.Secrets, transport: o.Transport, now: o.Now, rand: o.Rand, timeout: o.Timeout}
}

func (s *Service) SetRemote(r *Remote) { s.remote = r }

func (rm *Remote) row(ctx context.Context) (db.SkillRemote, bool, error) {
	row, err := rm.q.GetSkillRemote(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return db.SkillRemote{}, false, nil
	}
	if err != nil {
		return db.SkillRemote{}, false, ErrStorage
	}
	return row, true, nil
}

func (rm *Remote) state(ctx context.Context) (RemoteState, error) {
	row, ok, err := rm.row(ctx)
	if err != nil {
		return RemoteState{}, err
	}
	ps, err := rm.repo.pushState(row.LastPushed)
	if err != nil {
		return RemoteState{}, err
	}
	if !ok {
		return RemoteState{Branch: DefaultBranch, Ahead: ps.ahead}, nil
	}
	return RemoteState{
		Configured: true, URL: row.Url, Branch: row.Branch, PublicKey: row.PublicKey, HostKeyFingerprint: row.HostKey,
		LastPushed: row.LastPushed, LastPushedAt: row.LastPushedAt, LastError: row.LastError, Ahead: ps.ahead,
	}, nil
}

func (rm *Remote) Get(ctx context.Context) (RemoteState, error) {
	return rm.state(ctx)
}

func (rm *Remote) Status(ctx context.Context) (RemoteStatus, error) {
	st, err := rm.Get(ctx)
	if err != nil {
		return RemoteStatus{}, err
	}
	return RemoteStatus{Configured: st.Configured, Branch: st.Branch, Ahead: st.Ahead, LastPushedAt: st.LastPushedAt, LastError: st.LastError}, nil
}

func secretErr(err error) error {
	if errors.Is(err, secrets.ErrUnavailable) {
		return ErrSecretsUnavailable
	}
	return ErrStorage
}

func (rm *Remote) sealKey(ctx context.Context, id string) (string, string, error) {
	priv, pub, err := GenerateDeployKey(rm.rand)
	if err != nil {
		return "", "", err
	}
	sec := secrets.Secret{Kind: secrets.KindKey, Name: deployKeyName, Value: priv, Note: "Used by Popcan to push the skills repository to its git mirror", Private: true}
	newID, err := rm.secrets.Put(ctx, id, sec)
	if errors.Is(err, secrets.ErrNotFound) && id != "" {
		newID, err = rm.secrets.Put(ctx, "", sec)
	}
	if err != nil {
		return "", "", secretErr(err)
	}
	return newID, pub, nil
}

func (rm *Remote) Configure(ctx context.Context, rawURL, branch string) (RemoteState, error) {
	if _, err := ParseRemoteURL(rawURL); err != nil {
		return RemoteState{}, err
	}
	if branch == "" {
		branch = DefaultBranch
	}
	if !ValidBranch(branch) {
		return RemoteState{}, fmt.Errorf("%w: branch name", ErrInvalid)
	}
	rm.mu.Lock()
	defer rm.mu.Unlock()
	row, ok, err := rm.row(ctx)
	if err != nil {
		return RemoteState{}, err
	}
	created := ""
	if !ok {
		id, pub, err := rm.sealKey(ctx, "")
		if err != nil {
			return RemoteState{}, err
		}
		created = id
		row = db.SkillRemote{SecretID: id, PublicKey: pub}
	}
	if row.Url != rawURL {
		row.HostKey = ""
	}
	if row.Url != rawURL || row.Branch != branch {
		row.LastPushed, row.LastPushedAt, row.LastError = "", 0, ""
	}
	row.Url, row.Branch = rawURL, branch
	if err := rm.put(ctx, row); err != nil {
		if created != "" {
			_ = rm.secrets.Delete(ctx, created)
		}
		return RemoteState{}, err
	}
	return rm.state(ctx)
}

func (rm *Remote) put(ctx context.Context, row db.SkillRemote) error {
	err := rm.q.PutSkillRemote(ctx, db.PutSkillRemoteParams{
		Url: row.Url, Branch: row.Branch, SecretID: row.SecretID, PublicKey: row.PublicKey, HostKey: row.HostKey,
		LastPushed: row.LastPushed, LastPushedAt: row.LastPushedAt, LastError: row.LastError, UpdatedAt: rm.now().Unix(),
	})
	if err != nil {
		return ErrStorage
	}
	return nil
}

func (rm *Remote) Delete(ctx context.Context) error {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	row, ok, err := rm.row(ctx)
	if err != nil || !ok {
		return err
	}
	if err := rm.q.DeleteSkillRemote(ctx); err != nil {
		return ErrStorage
	}
	_ = rm.secrets.Delete(ctx, row.SecretID)
	return nil
}

func (rm *Remote) RotateKey(ctx context.Context) (RemoteState, error) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	row, ok, err := rm.row(ctx)
	if err != nil {
		return RemoteState{}, err
	}
	if !ok {
		return RemoteState{}, ErrRemoteNotConfigured
	}
	id, pub, err := rm.sealKey(ctx, row.SecretID)
	if err != nil {
		return RemoteState{}, err
	}
	row.SecretID, row.PublicKey = id, pub
	if row.LastError == PushErrAuth {
		row.LastError = ""
	}
	if err := rm.put(ctx, row); err != nil {
		return RemoteState{}, err
	}
	return rm.state(ctx)
}

func (rm *Remote) ResetHostKey(ctx context.Context) (RemoteState, error) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	row, ok, err := rm.row(ctx)
	if err != nil {
		return RemoteState{}, err
	}
	if !ok {
		return RemoteState{}, ErrRemoteNotConfigured
	}
	row.HostKey = ""
	if row.LastError == PushErrHostKeyChanged {
		row.LastError = ""
	}
	if err := rm.put(ctx, row); err != nil {
		return RemoteState{}, err
	}
	return rm.state(ctx)
}

func (rm *Remote) Push(ctx context.Context) (RemoteState, error) {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	row, ok, err := rm.row(ctx)
	if err != nil {
		return RemoteState{}, err
	}
	if !ok {
		return RemoteState{}, ErrRemoteNotConfigured
	}
	target, err := ParseRemoteURL(row.Url)
	if err != nil {
		return RemoteState{}, err
	}
	if !ValidBranch(row.Branch) {
		return RemoteState{}, fmt.Errorf("%w: branch name", ErrInvalid)
	}
	key, err := rm.secrets.Value(ctx, row.SecretID, deployKeyReader)
	if err != nil {
		return RemoteState{}, secretErr(err)
	}
	var seen string
	hostKeyRefused := false
	check := func(k ssh.PublicKey) error {
		fp, err := CheckHostKey(row.HostKey, k)
		if err != nil {
			hostKeyRefused = true
			return err
		}
		seen = fp
		return nil
	}
	endpoint, auth, err := rm.transport.Prepare(target, []byte(key), check)
	if err != nil {
		return RemoteState{}, err
	}
	pctx, cancel := context.WithTimeout(ctx, rm.timeout)
	defer cancel()
	hash, err := rm.repo.push(pctx, endpoint, row.Branch, auth)
	if err != nil {
		if errors.Is(err, ErrNothingToPush) {
			return RemoteState{}, err
		}
		kind, perr := classifyPush(pctx, err, hostKeyRefused)
		if uerr := rm.q.SetSkillRemoteError(context.WithoutCancel(ctx), kind); uerr != nil {
			return RemoteState{}, ErrStorage
		}
		return RemoteState{}, perr
	}
	hostKey := row.HostKey
	if hostKey == "" {
		hostKey = seen
	}
	if err := rm.q.SetSkillRemotePushed(context.WithoutCancel(ctx), db.SetSkillRemotePushedParams{HostKey: hostKey, LastPushed: hash, LastPushedAt: rm.now().Unix()}); err != nil {
		return RemoteState{}, ErrStorage
	}
	return rm.state(ctx)
}

func classifyPush(ctx context.Context, err error, hostKeyRefused bool) (string, error) {
	var netErr net.Error
	var opErr *net.OpError
	msg := err.Error()
	switch {
	case hostKeyRefused || errors.Is(err, ErrHostKeyChanged):
		return PushErrHostKeyChanged, ErrHostKeyChanged
	case errors.Is(err, plumbing.ErrObjectNotFound) || strings.Contains(msg, "non-fast-forward") || errors.Is(err, git.ErrForceNeeded):
		return PushErrRejected, ErrRemoteRejected
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout():
		return PushErrTimeout, ErrRemoteTimeout
	case errors.Is(err, transport.ErrAuthenticationRequired) || errors.Is(err, transport.ErrAuthorizationFailed) || strings.Contains(msg, "unable to authenticate"):
		return PushErrAuth, ErrRemoteAuth
	case errors.Is(err, transport.ErrRepositoryNotFound):
		return PushErrNotFound, ErrRemoteNotFound
	case errors.As(err, &opErr):
		return PushErrUnreachable, ErrRemoteUnreachable
	}
	return PushErrFailed, ErrRemoteFailed
}

func (r *Repo) push(ctx context.Context, endpoint, branch string, auth transport.AuthMethod) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ref, err := r.r.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return "", ErrNothingToPush
	}
	if err != nil {
		return "", ErrStorage
	}
	if !ref.Name().IsBranch() {
		return "", ErrStorage
	}
	remote := git.NewRemote(r.r.Storer, &config.RemoteConfig{Name: "mirror", URLs: []string{endpoint}})
	spec := config.RefSpec(ref.Name().String() + ":" + plumbing.NewBranchReferenceName(branch).String())
	if err := spec.Validate(); err != nil {
		return "", fmt.Errorf("%w: branch name", ErrInvalid)
	}
	err = remote.PushContext(ctx, &git.PushOptions{RemoteName: "mirror", RefSpecs: []config.RefSpec{spec}, Auth: auth})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return "", err
	}
	return ref.Hash().String(), nil
}

type pushState struct {
	ahead     int
	last      plumbing.Hash
	unpushed  map[plumbing.Hash]bool
	exact     bool
	ancestors map[plumbing.Hash]bool
}

func (p pushState) pushed(hash string) bool {
	if p.last.IsZero() {
		return false
	}
	h := plumbing.NewHash(hash)
	if h == p.last {
		return true
	}
	if p.unpushed[h] {
		return false
	}
	if p.exact {
		return true
	}
	return p.ancestors[h]
}

func (r *Repo) pushState(last string) (pushState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	head, err := r.head()
	if err != nil {
		return pushState{}, err
	}
	ps := pushState{unpushed: map[plumbing.Hash]bool{}}
	if head == nil {
		return ps, nil
	}
	if len(last) == 40 && validRev(last) {
		if _, err := r.r.CommitObject(plumbing.NewHash(last)); err == nil {
			ps.last = plumbing.NewHash(last)
		}
	}
	foundLast := head.Hash == ps.last
	complete := true
	queue := []plumbing.Hash{head.Hash}
	if foundLast {
		queue = nil
	}
	for len(queue) > 0 {
		h := queue[0]
		queue = queue[1:]
		if ps.unpushed[h] {
			continue
		}
		if len(ps.unpushed) >= aheadWalkCap {
			complete = false
			break
		}
		ps.unpushed[h] = true
		c, err := r.r.CommitObject(h)
		if err != nil {
			return pushState{}, ErrStorage
		}
		for _, p := range c.ParentHashes {
			if p == ps.last {
				foundLast = true
				continue
			}
			queue = append(queue, p)
		}
	}
	ps.ahead = min(len(ps.unpushed), MaxAhead)
	ps.exact = foundLast && complete && !ps.last.IsZero()
	if !ps.exact && !ps.last.IsZero() {
		ps.ancestors = map[plumbing.Hash]bool{}
		queue = []plumbing.Hash{ps.last}
		for len(queue) > 0 && len(ps.ancestors) < ancestorWalkCap {
			h := queue[0]
			queue = queue[1:]
			if ps.ancestors[h] {
				continue
			}
			ps.ancestors[h] = true
			c, err := r.r.CommitObject(h)
			if err != nil {
				return pushState{}, ErrStorage
			}
			queue = append(queue, c.ParentHashes...)
		}
	}
	return ps, nil
}

func (s *Service) MarkPushed(ctx context.Context, commits []Commit) ([]Commit, error) {
	if s.remote == nil || len(commits) == 0 {
		return commits, nil
	}
	row, _, err := s.remote.row(ctx)
	if err != nil {
		return nil, err
	}
	ps, err := s.repo.pushState(row.LastPushed)
	if err != nil {
		return nil, err
	}
	for i := range commits {
		commits[i].Pushed = ps.pushed(commits[i].Hash)
	}
	return commits, nil
}
