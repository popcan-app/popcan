package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	good     = "correct horse battery"
	wrong    = "nope nope nope"
	stranger = "203.0.113.9"
	home     = "198.51.100.1"
)

var panel = RP{ID: "panel.example", Origin: "https://panel.example"}

func countHashes(s *Service) *atomic.Int64 {
	n := &atomic.Int64{}
	hash, check := s.hash, s.check
	s.hash = func(pw string) (string, error) { n.Add(1); return hash(pw) }
	s.check = func(enc, pw string) bool { n.Add(1); return check(enc, pw) }
	return n
}

type passkey struct {
	key *ecdsa.PrivateKey
	id  []byte
}

func addPasskey(t *testing.T, s *Service) passkey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := key.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	cose := slices.Concat([]byte{0xa5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21, 0x58, 0x20}, pub[1:33], []byte{0x22, 0x58, 0x20}, pub[33:])
	p := passkey{key: key, id: []byte("credential-1")}
	b, err := json.Marshal(webauthn.Credential{ID: p.id, PublicKey: cose})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.q.CreatePasskey(t.Context(), db.CreatePasskeyParams{ID: base64.RawURLEncoding.EncodeToString(p.id), Name: "Key", Credential: string(b), CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	return p
}

func (p passkey) sign(t *testing.T, options json.RawMessage) []byte {
	t.Helper()
	var o struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal(options, &o); err != nil || o.PublicKey.Challenge == "" {
		t.Fatalf("options: %v", err)
	}
	client := fmt.Appendf(nil, `{"type":"webauthn.get","challenge":%q,"origin":%q}`, o.PublicKey.Challenge, panel.Origin)
	rp, hash := sha256.Sum256([]byte(panel.ID)), sha256.Sum256(client)
	data := append(rp[:], 0x05, 0, 0, 0, 1)
	digest := sha256.Sum256(slices.Concat(data, hash[:]))
	sig, err := ecdsa.SignASN1(rand.Reader, p.key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	e := base64.RawURLEncoding.EncodeToString
	return fmt.Appendf(nil, `{"id":%q,"rawId":%q,"type":"public-key","response":{"clientDataJSON":%q,"authenticatorData":%q,"signature":%q}}`, e(p.id), e(p.id), e(client), e(data), e(sig))
}

func TestWrongPasswordsLimitOnlyWhoSendsThem(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, now := ownerSvc(t)
	for i := range maxFailures {
		if _, err := s.Login(ctx, stranger, wrong, ""); !errors.Is(err, ErrBadCredentials) {
			t.Fatalf("%d: %v", i, err)
		}
	}
	hashes := countHashes(s)
	if _, err := s.Login(ctx, stranger, good, ""); !errors.Is(err, ErrRateLimited) || hashes.Load() != 0 {
		t.Fatalf("not limited: %v after %d hashes", err, hashes.Load())
	}
	for range 2 * maxFailures {
		if _, err := s.Login(ctx, home, good, ""); err != nil {
			t.Fatalf("the owner is locked out: %v", err)
		}
	}
	*now = now.Add(failWindow + time.Second)
	if _, err := s.Login(ctx, stranger, good, ""); err != nil {
		t.Fatal(err)
	}
}

func TestParallelAttemptsPassNeitherTheLimitNorTheHashSlots(t *testing.T) {
	t.Parallel()
	s, _ := ownerSvc(t)
	var hashes, running, most atomic.Int64
	var once sync.Once
	full, open := make(chan struct{}), make(chan struct{})
	s.check = func(string, string) bool {
		hashes.Add(1)
		n := running.Add(1)
		for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
		}
		if n == maxHashing {
			once.Do(func() { close(full) })
		}
		<-open
		running.Add(-1)
		return false
	}
	var refused atomic.Int64
	var wg sync.WaitGroup
	limited := make(chan struct{}, 5*maxFailures)
	for range 5 * maxFailures {
		wg.Go(func() {
			if _, err := s.Login(context.Background(), stranger, wrong, ""); errors.Is(err, ErrRateLimited) {
				refused.Add(1)
				limited <- struct{}{}
			}
		})
	}
	<-full
	for range 4 * maxFailures {
		<-limited
	}
	close(open)
	wg.Wait()
	if hashes.Load() != maxFailures || refused.Load() != 4*maxFailures || most.Load() > maxHashing {
		t.Fatalf("%d hashes, %d refused, %d at once", hashes.Load(), refused.Load(), most.Load())
	}
}

func TestAFloodOfWrongPasswordsLeavesPasskeysAndCodesWorking(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _ := ownerSvc(t)
	key := addPasskey(t, s)
	codes, err := s.NewRecoveryCodes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 * maxAttempts {
		_, _ = s.Login(ctx, fmt.Sprintf("visitor-%d", i), wrong, "")
	}
	if n := len(s.passwords.list); n > maxAttempts {
		t.Fatalf("%d attempts kept", n)
	}
	if _, err := s.Login(ctx, home, good, ""); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("many addresses together are not limited: %v", err)
	}
	hashes := countHashes(s)
	opts, id, err := s.BeginPasskeyLogin(ctx, panel, home)
	if err != nil {
		t.Fatal(err)
	}
	answer := key.sign(t, opts)
	sess, err := s.FinishPasskeyLogin(ctx, panel, id, answer, "")
	if err != nil {
		t.Fatalf("the passkey is locked out: %v", err)
	}
	if p, err := s.Authenticate(ctx, sess); err != nil || p.Kind != "owner" {
		t.Fatal(err)
	}
	if _, err := s.FinishPasskeyLogin(ctx, panel, id, answer, ""); !errors.Is(err, ErrBadToken) {
		t.Fatalf("a replayed passkey answer: %v", err)
	}
	if hashes.Load() != 0 {
		t.Fatal("a passkey cost a password hash")
	}
	link, err := s.RedeemRecoveryCode(ctx, codes[0])
	if err != nil {
		t.Fatalf("the recovery code is locked out: %v", err)
	}
	if _, err := s.Recover(ctx, link, "another long password", ""); err != nil {
		t.Fatal(err)
	}
}

func TestAFloodOfPasskeySignInsKeepsTheOwnersOwn(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _ := ownerSvc(t)
	key := addPasskey(t, s)
	opts, id, err := s.BeginPasskeyLogin(ctx, panel, home)
	if err != nil {
		t.Fatal(err)
	}
	for range maxCeremony + 100 {
		_, junk, err := s.BeginPasskeyLogin(ctx, panel, stranger)
		if err != nil {
			t.Fatalf("passkeys are locked out: %v", err)
		}
		if junk == "" {
			t.Fatal("no ceremony")
		}
	}
	if len(s.ceremonies.open) > maxCeremony {
		t.Fatalf("%d ceremonies", len(s.ceremonies.open))
	}
	if _, err := s.FinishPasskeyLogin(ctx, panel, id, key.sign(t, opts), ""); err != nil {
		t.Fatalf("the owner's sign-in was pushed out: %v", err)
	}
	other := strangersKey(t)
	opts, id, _ = s.BeginPasskeyLogin(ctx, panel, stranger)
	if _, err := s.FinishPasskeyLogin(ctx, panel, id, other.sign(t, opts), ""); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("a foreign key signed in: %v", err)
	}
}

func strangersKey(t *testing.T) passkey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return passkey{key: key, id: []byte("credential-1")}
}

func TestAWrongTokenCostsNoPasswordHash(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	fresh, _ := newSvc(t)
	s, now := ownerSvc(t)
	expired, _ := s.NewSetupToken(ctx, PurposeRecover, time.Minute)
	*now = now.Add(2 * time.Minute)
	setup, _ := s.NewSetupToken(ctx, PurposeSetup, time.Hour)
	used, _ := s.NewSetupToken(ctx, PurposeRecover, time.Hour)
	if _, err := s.Recover(ctx, used, good, ""); err != nil {
		t.Fatal(err)
	}
	hashes, first := countHashes(s), countHashes(fresh)
	for _, tok := range []string{"", "pcu_guess", expired, setup, used} {
		if _, err := s.Recover(ctx, tok, "another long password", ""); !errors.Is(err, ErrBadToken) {
			t.Fatal(err)
		}
		if _, err := fresh.Setup(ctx, tok, "Me", good, ""); !errors.Is(err, ErrBadToken) {
			t.Fatal(err)
		}
	}
	if hashes.Load() != 0 || first.Load() != 0 {
		t.Fatalf("%d and %d hashes", hashes.Load(), first.Load())
	}
	if _, err := s.Login(ctx, home, good, ""); err != nil {
		t.Fatal(err)
	}
}

func TestAVisitorWhoLeftWhileWaitingCostsNothing(t *testing.T) {
	t.Parallel()
	s, _ := ownerSvc(t)
	hashes := countHashes(s)
	for range maxHashing {
		s.hashing <- struct{}{}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.checkPassword(ctx, "", good); !errors.Is(err, ErrRateLimited) {
		t.Fatal(err)
	}
	for range 2 * maxFailures {
		if _, err := s.Login(ctx, home, good, ""); err == nil {
			t.Fatal("signed in without a hash")
		}
	}
	for range maxHashing {
		<-s.hashing
	}
	if hashes.Load() != 0 || len(s.passwords.list) != 0 {
		t.Fatalf("%d hashes, %d attempts", hashes.Load(), len(s.passwords.list))
	}
	if _, err := s.Login(t.Context(), home, good, ""); err != nil {
		t.Fatal(err)
	}
}
