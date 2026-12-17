package gitssh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"database/sql"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	MaxKeys     = 20
	MaxKeyBytes = 16 << 10
	maxKeyName  = 60
	minRSA      = 2048
	hostKeyName = "Git over SSH, host key"
	hostReader  = "Git over SSH"
	touchEvery  = int64(60)
)

var (
	ErrInvalid     = errors.New("gitssh: invalid")
	ErrNotFound    = errors.New("gitssh: not found")
	ErrExists      = errors.New("gitssh: the key is there already")
	ErrFull        = errors.New("gitssh: too many keys")
	ErrStorage     = errors.New("gitssh: storage failed")
	ErrUnavailable = errors.New("gitssh: the Stash is unavailable")
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}

// usable says why a kind of key is not taken: the old and weak ones, and certificates, whose rules nobody would read.
func usable(k ssh.PublicKey) error {
	switch k.Type() {
	case ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521, ssh.KeyAlgoSKED25519, ssh.KeyAlgoSKECDSA256:
		return nil
	case ssh.KeyAlgoRSA:
		if c, ok := k.(ssh.CryptoPublicKey); ok {
			if r, ok := c.CryptoPublicKey().(*rsa.PublicKey); ok && r.N.BitLen() >= minRSA {
				return nil
			}
		}
		return invalid("an RSA key needs at least %d bits; make a new one with ssh-keygen -t ed25519", minRSA)
	}
	return invalid("this kind of key is not taken; make one with ssh-keygen -t ed25519")
}

// ParseKey reads one line of a .pub file.
func ParseKey(line string) (k ssh.PublicKey, comment string, err error) {
	line = strings.TrimSpace(line)
	if strings.Contains(line, "PRIVATE KEY") {
		return nil, "", invalid("this is a private key: keep it to yourself and paste the line of the .pub file")
	}
	if line == "" || len(line) > MaxKeyBytes || strings.ContainsAny(line, "\r\n") {
		return nil, "", invalid("paste the one line of the .pub file")
	}
	k, comment, options, rest, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil || len(options) > 0 || len(rest) > 0 {
		return nil, "", invalid("paste the one line of the .pub file, such as ssh-ed25519 AAAA... name")
	}
	return k, comment, usable(k)
}

func cleanName(names ...string) string {
	for _, s := range names {
		s = strings.Map(func(r rune) rune {
			if r == unicode.ReplacementChar || !unicode.IsPrint(r) {
				return -1
			}
			return r
		}, strings.TrimSpace(s))
		if r := []rune(s); len(r) > maxKeyName {
			s = string(r[:maxKeyName])
		}
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return "SSH key"
}

type GitKey struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Type        string `json:"type" doc:"Such as ssh-ed25519"`
	Fingerprint string `json:"fingerprint"`
	CreatedAt   int64  `json:"createdAt"`
	LastUsedAt  int64  `json:"lastUsedAt" doc:"0 until a git client signs in with it"`
}

func view(r db.GitKey) GitKey {
	t, _, _ := strings.Cut(r.PublicKey, " ")
	return GitKey{ID: r.ID, Name: r.Name, Type: t, Fingerprint: r.Fingerprint, CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt}
}

// Keys are the owner's public keys and the key of the server itself.
type Keys struct {
	q       *db.Queries
	secrets secrets.Store
	now     func() time.Time
	mu      sync.Mutex
}

func NewKeys(q *db.Queries, s secrets.Store, now func() time.Time) *Keys {
	return &Keys{q: q, secrets: s, now: now}
}

func (k *Keys) List(ctx context.Context) ([]GitKey, error) {
	rows, err := k.q.ListGitKeys(ctx)
	if err != nil {
		return nil, ErrStorage
	}
	out := make([]GitKey, 0, len(rows))
	for _, r := range rows {
		out = append(out, view(r))
	}
	return out, nil
}

func (k *Keys) Add(ctx context.Context, name, line string) (GitKey, error) {
	key, comment, err := ParseKey(line)
	if err != nil {
		return GitKey{}, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	r := db.GitKey{
		ID: ids.New("gkey_"), Name: cleanName(name, comment), Fingerprint: ssh.FingerprintSHA256(key),
		PublicKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))), CreatedAt: k.now().Unix(),
	}
	if _, err := k.q.GetGitKeyByFingerprint(ctx, r.Fingerprint); err == nil {
		return GitKey{}, ErrExists
	} else if !errors.Is(err, sql.ErrNoRows) {
		return GitKey{}, ErrStorage
	}
	if n, err := k.q.CountGitKeys(ctx); err != nil {
		return GitKey{}, ErrStorage
	} else if n >= MaxKeys {
		return GitKey{}, ErrFull
	}
	if err := k.q.InsertGitKey(ctx, db.InsertGitKeyParams{ID: r.ID, Name: r.Name, Fingerprint: r.Fingerprint, PublicKey: r.PublicKey, CreatedAt: r.CreatedAt}); err != nil {
		return GitKey{}, ErrStorage
	}
	return view(r), nil
}

func (k *Keys) Delete(ctx context.Context, id string) error {
	n, err := k.q.DeleteGitKey(ctx, id)
	if err != nil {
		return ErrStorage
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (k *Keys) Allowed(ctx context.Context, pub ssh.PublicKey) (id, name string, ok bool) {
	r, err := k.q.GetGitKeyByFingerprint(ctx, ssh.FingerprintSHA256(pub))
	if err != nil || r.PublicKey != strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))) {
		return "", "", false
	}
	return r.ID, r.Name, true
}

func (k *Keys) Used(ctx context.Context, id string) {
	rows, err := k.q.ListGitKeys(ctx)
	if err != nil {
		return
	}
	now := k.now().Unix()
	for _, r := range rows {
		if r.ID == id && now-r.LastUsedAt >= touchEvery {
			_ = k.q.TouchGitKey(ctx, db.TouchGitKeyParams{LastUsedAt: now, ID: id})
		}
	}
}

// HostKey is the public part of the server's own key, nil before it was made.
func (k *Keys) HostKey(ctx context.Context) (ssh.PublicKey, error) {
	row, err := k.q.GetGitHost(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, ErrStorage
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(row.PublicKey))
	if err != nil {
		return nil, ErrStorage
	}
	return pub, nil
}

// Signer is the server's own key. It is made once and kept in the Stash; a new one is made only when the owner
// deleted that entry, since every client warns about a server whose key changed.
func (k *Keys) Signer(ctx context.Context) (ssh.Signer, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	row, err := k.q.GetGitHost(ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, ErrStorage
	}
	if err == nil {
		value, err := k.secrets.Value(ctx, row.SecretID, hostReader)
		if err != nil && !errors.Is(err, secrets.ErrNotFound) {
			return nil, ErrUnavailable
		}
		if err == nil {
			signer, perr := ssh.ParsePrivateKey([]byte(value))
			if perr != nil || strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) != row.PublicKey {
				return nil, ErrStorage
			}
			return signer, nil
		}
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, ErrStorage
	}
	block, err := ssh.MarshalPrivateKey(priv, "popcan")
	if err != nil {
		return nil, ErrStorage
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		return nil, ErrStorage
	}
	id, err := k.secrets.Put(ctx, "", secrets.Secret{
		Kind: secrets.KindKey, Name: hostKeyName, Value: string(pem.EncodeToMemory(block)), Private: true,
		Note: "Proves this server to your git client. If you delete it, a new one is made and git warns that the server changed.",
	})
	if err != nil {
		return nil, ErrUnavailable
	}
	if err := k.q.PutGitHost(ctx, db.PutGitHostParams{SecretID: id, PublicKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))), CreatedAt: k.now().Unix()}); err != nil {
		_ = k.secrets.Delete(ctx, id)
		return nil, ErrStorage
	}
	return signer, nil
}
