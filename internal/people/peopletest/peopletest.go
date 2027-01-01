// Package peopletest has a passkey in software and a fake of the apps people open.
package peopletest

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/people"
)

const (
	present  = 0x01
	verified = 0x04
	attested = 0x40
)

// Key is a passkey. Unverified, it does not ask who holds it.
type Key struct {
	ID         []byte
	Unverified bool

	key    *ecdsa.PrivateKey
	handle []byte
	count  uint32
}

func NewKey(t testing.TB) *Key {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		t.Fatal(err)
	}
	return &Key{ID: id, key: key}
}

// Handle is who the key says it belongs to.
func (k *Key) Handle(handle []byte) { k.handle = handle }

var b64 = base64.RawURLEncoding.EncodeToString

func options(t testing.TB, raw json.RawMessage) (challenge string, handle []byte) {
	t.Helper()
	var o struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
			User      struct {
				ID string `json:"id"`
			} `json:"user"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal(raw, &o); err != nil || o.PublicKey.Challenge == "" {
		t.Fatalf("options %s: %v", raw, err)
	}
	handle, err := base64.RawURLEncoding.DecodeString(o.PublicKey.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	return o.PublicKey.Challenge, handle
}

func (k *Key) data(rp auth.RP, flags byte) []byte {
	if !k.Unverified {
		flags |= verified
	}
	k.count++
	hash := sha256.Sum256([]byte(rp.ID))
	return binary.BigEndian.AppendUint32(append(hash[:], present|flags), k.count)
}

func client(kind, challenge string, rp auth.RP) []byte {
	return fmt.Appendf(nil, `{"type":%q,"challenge":%q,"origin":%q}`, kind, challenge, rp.Origin)
}

// Make answers the options of a new passkey.
func (k *Key) Make(t testing.TB, rp auth.RP, raw json.RawMessage) json.RawMessage {
	t.Helper()
	challenge, handle := options(t, raw)
	k.handle = handle
	pub, err := k.key.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	data := append(k.data(rp, attested), make([]byte, 16)...)
	data = append(binary.BigEndian.AppendUint16(data, uint16(len(k.ID))), k.ID...)
	data = slices.Concat(data, []byte{0xa5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21, 0x58, 0x20}, pub[1:33], []byte{0x22, 0x58, 0x20}, pub[33:])
	object := slices.Concat([]byte{0xa3, 0x63}, []byte("fmt"), []byte{0x64}, []byte("none"), []byte{0x67}, []byte("attStmt"), []byte{0xa0, 0x68}, []byte("authData"), []byte{0x58, byte(len(data))}, data)
	return fmt.Appendf(nil, `{"id":%q,"rawId":%q,"type":"public-key","response":{"clientDataJSON":%q,"attestationObject":%q}}`,
		b64(k.ID), b64(k.ID), b64(client("webauthn.create", challenge, rp)), b64(object))
}

// Sign answers the options of a sign-in.
func (k *Key) Sign(t testing.TB, rp auth.RP, raw json.RawMessage) json.RawMessage {
	t.Helper()
	challenge, _ := options(t, raw)
	said, data := client("webauthn.get", challenge, rp), k.data(rp, 0)
	hash := sha256.Sum256(said)
	digest := sha256.Sum256(slices.Concat(data, hash[:]))
	sig, err := ecdsa.SignASN1(rand.Reader, k.key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Appendf(nil, `{"id":%q,"rawId":%q,"type":"public-key","response":{"clientDataJSON":%q,"authenticatorData":%q,"signature":%q,"userHandle":%q}}`,
		b64(k.ID), b64(k.ID), b64(said), b64(data), b64(sig), b64(k.handle))
}

// Giving is Apps that come to accounts for people as By says.
type Giving struct {
	Apps
	By map[string]people.Accounts
}

func (g Giving) Accounts(_ context.Context, ids []string) (map[string]people.Accounts, error) {
	out := map[string]people.Accounts{}
	for _, id := range ids {
		if how, ok := g.By[id]; ok {
			out[id] = how
		}
	}
	return out, nil
}

// Accounts says that no app gives anybody an account.
func (Apps) Accounts(context.Context, []string) (map[string]people.Accounts, error) { return nil, nil }

// Apps is people.Apps: it knows the apps of the list and leaves out the others.
type Apps []people.MyApp

func (a Apps) ForPeople(_ context.Context, ids []string) ([]people.MyApp, error) {
	out := []people.MyApp{}
	for _, x := range a {
		if slices.Contains(ids, x.ID) {
			out = append(out, x)
		}
	}
	return out, nil
}
