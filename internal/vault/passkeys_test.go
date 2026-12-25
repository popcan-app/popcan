package vault

import (
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

func createReq(rpID string, algs ...int) deviceapi.PasskeyCreate {
	params := make([]deviceapi.CredentialParam, 0, len(algs))
	for _, a := range algs {
		params = append(params, deviceapi.CredentialParam{Type: "public-key", Alg: a})
	}
	return deviceapi.PasskeyCreate{
		RequestID: "r1", RP: deviceapi.RelyingParty{ID: rpID, Name: "Example"},
		User:   deviceapi.PasskeyUser{ID: "dXNlci1oYW5kbGU", Name: "ada@example.com", DisplayName: "Ada"},
		Origin: "https://" + rpID, PubKeyCredParams: params, Attestation: "none",
	}
}

func pubFromSPKI(t *testing.T, spki []byte) *ecdsa.PublicKey {
	t.Helper()
	k, err := x509.ParsePKIXPublicKey(spki)
	if err != nil {
		t.Fatal(err)
	}
	ec, ok := k.(*ecdsa.PublicKey)
	if !ok {
		t.Fatal("not an ecdsa key")
	}
	return ec
}

func TestPasskeyCreateAndSign(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newSvc(t)
	res, err := s.CreatePasskey(ctx, createReq("example.com", algES256), "", you)
	if err != nil {
		t.Fatal(err)
	}
	if res.CredentialID == "" || res.Alg != algES256 || len(res.PublicKey) == 0 || len(res.AttestationObject) == 0 {
		t.Fatalf("res %+v", res)
	}
	pub := pubFromSPKI(t, res.PublicKey)

	list, err := s.Passkeys(ctx)
	if err != nil || len(list) != 1 || list[0].RPID != "example.com" || list[0].ID != res.CredentialID || list[0].UserHandle != "dXNlci1oYW5kbGU" {
		t.Fatalf("list %+v err=%v", list, err)
	}

	hash := sha256.Sum256([]byte("client-data-one"))
	a, err := s.SignPasskey(ctx, res.CredentialID, "example.com", 0, hash[:], you)
	if err != nil {
		t.Fatal(err)
	}
	if a.UserHandle != "dXNlci1oYW5kbGU" {
		t.Fatalf("user handle %q", a.UserHandle)
	}
	digest := sha256.Sum256(append(slices.Clone(a.AuthenticatorData), hash[:]...))
	if !ecdsa.VerifyASN1(pub, digest[:], a.Signature) {
		t.Fatal("signature does not verify against the credential public key")
	}

	a2, err := s.SignPasskey(ctx, res.CredentialID, "example.com", 0, hash[:], you)
	if err != nil {
		t.Fatal(err)
	}
	if c1, c2 := signCount(t, a.AuthenticatorData), signCount(t, a2.AuthenticatorData); c1 != 0 || c2 != 0 {
		t.Fatalf("the sign counter must stay zero: %d then %d", c1, c2)
	}
	if list, err = s.Passkeys(ctx); err != nil || list[0].LastUsed != s.now().UnixMilli() {
		t.Fatalf("last used %d, want milliseconds (err=%v)", list[0].LastUsed, err)
	}
}

func signCount(t *testing.T, authData []byte) uint32 {
	t.Helper()
	if len(authData) < 37 {
		t.Fatalf("authData too short: %d", len(authData))
	}
	return uint32(authData[33])<<24 | uint32(authData[34])<<16 | uint32(authData[35])<<8 | uint32(authData[36])
}

// TestPasskeySignForeignOrigin covers the attack where an app drives a sign-in whose relying party is not the one the
// credential was registered for: the server must refuse rather than sign for a foreign origin.
func TestPasskeySignForeignOrigin(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newSvc(t)
	res, err := s.CreatePasskey(ctx, createReq("example.com", algES256), "", you)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte("x"))
	if _, err := s.SignPasskey(ctx, res.CredentialID, "evil.example", 0, hash[:], you); !errors.Is(err, ErrNotFound) {
		t.Fatalf("signed for a foreign relying party: %v", err)
	}
}

func TestPasskeySignUnknownCredential(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newSvc(t)
	if _, err := s.CreatePasskey(ctx, createReq("example.com", algES256), "", you); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte("x"))
	if _, err := s.SignPasskey(ctx, "not-a-real-credential-id", "example.com", 0, hash[:], you); !errors.Is(err, ErrNotFound) {
		t.Fatalf("signed for an unknown credential: %v", err)
	}
}

// TestPasskeySignAmbiguousDiscoverable covers a discoverable request (no credential id) when more than one resident
// credential exists for the relying party: the server must refuse rather than sign as an arbitrary account.
func TestPasskeySignAmbiguousDiscoverable(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newSvc(t)
	if _, err := s.CreatePasskey(ctx, createReq("example.com", algES256), "", you); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte("discoverable"))
	if _, err := s.SignPasskey(ctx, "", "example.com", 0, hash[:], you); err != nil {
		t.Fatalf("a single resident credential did not sign a discoverable request: %v", err)
	}
	second := createReq("example.com", algES256)
	second.User.ID = "c2Vjb25kLWFjY291bnQ"
	if _, err := s.CreatePasskey(ctx, second, "", you); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignPasskey(ctx, "", "example.com", 0, hash[:], you); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an ambiguous discoverable request signed one of several credentials: %v", err)
	}
	list, err := s.Passkeys(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("list %+v err=%v", list, err)
	}
	if _, err := s.SignPasskey(ctx, list[0].ID, "example.com", 0, hash[:], you); err != nil {
		t.Fatalf("a named credential did not resolve unambiguously: %v", err)
	}
}

func TestPasskeyCreateExcluded(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newSvc(t)
	res, err := s.CreatePasskey(ctx, createReq("example.com", algES256), "", you)
	if err != nil {
		t.Fatal(err)
	}
	req := createReq("example.com", algES256)
	req.ExcludeCredentials = []deviceapi.CredentialDescriptor{{Type: "public-key", ID: res.CredentialID}}
	if _, err := s.CreatePasskey(ctx, req, "", you); !errors.Is(err, ErrExcluded) {
		t.Fatalf("excluded credential was re-registered: %v", err)
	}
}

func TestPasskeyCreateUnsupportedAlg(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newSvc(t)
	if _, err := s.CreatePasskey(ctx, createReq("example.com", -257), "", you); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("unsupported algorithm accepted: %v", err)
	}
}

func TestPasskeyDeleteKicksSync(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newSvc(t)
	kicked := 0
	s.OnPasskeyChange(func() { kicked++ })
	res, err := s.CreatePasskey(ctx, createReq("example.com", algES256), "", you)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := s.Passkeys(ctx)
	id := list[0]
	_ = res
	// Find the entry id via List, then delete it.
	items, err := s.List(ctx, string(KindLogin), partPasskey, "", "", "", 10)
	if err != nil || len(items.Items) != 1 {
		t.Fatalf("list items %+v err=%v", items, err)
	}
	if err := s.Delete(ctx, items.Items[0].ID, you); err != nil {
		t.Fatal(err)
	}
	if kicked != 1 {
		t.Fatalf("delete did not notify the sync engine: %d", kicked)
	}
	if left, _ := s.Passkeys(ctx); len(left) != 0 {
		t.Fatalf("passkey still offered after delete: %+v %v", left, id)
	}
}
