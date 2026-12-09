package peers

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/contracts/id"

	"github.com/popcan-app/popcan/internal/store/db"
)

func keyOf(seed byte) ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
}

func TestOpenRotation(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	old, next, other := keyOf(1), keyOf(2), keyOf(3)
	good, err := signRotation(old, next, now)
	if err != nil {
		t.Fatal(err)
	}
	o, n, err := OpenRotation(good, now)
	if err != nil || !o.Equal(old.Public()) || !n.Equal(next.Public()) {
		t.Fatalf("good statement: %v", err)
	}
	edit := func(f func(*rotation)) []byte {
		var r rotation
		_ = json.Unmarshal(good, &r)
		f(&r)
		b, _ := json.Marshal(r)
		return b
	}
	forged, _ := signRotation(other, next, now)
	sameKey, _ := signRotation(old, old, now)
	otherID, _ := id.EncodeID(other.Public().(ed25519.PublicKey))
	for name, b := range map[string][]byte{
		"expired":         mustSign(t, old, next, now.Add(-rotationLife-time.Second)),
		"from the future": mustSign(t, old, next, now.Add(rotationSkew+time.Second)),
		"version":         edit(func(r *rotation) { r.V = 2 }),
		"swapped":         edit(func(r *rotation) { r.SigOld, r.SigNew = r.SigNew, r.SigOld }),
		"other new key":   edit(func(r *rotation) { r.New = otherID }),
		"other old key":   edit(func(r *rotation) { r.Old = otherID }),
		"moved time":      edit(func(r *rotation) { r.At++ }),
		"no new sig":      edit(func(r *rotation) { r.SigNew = nil }),
		"forged old":      forged[:len(forged)-1],
		"same key":        sameKey,
		"unknown field":   []byte(strings.Replace(string(good), `{"v"`, `{"x":1,"v"`, 1)),
		"trailing":        append(append([]byte{}, good...), []byte(` {}`)...),
		"oversized":       bytes.Repeat([]byte(" "), MaxRotation+1),
		"empty":           nil,
	} {
		if _, _, err := OpenRotation(b, now); !errors.Is(err, ErrRotation) {
			t.Errorf("%s: accepted", name)
		}
	}
}

func mustSign(t *testing.T, old, next ed25519.PrivateKey, at time.Time) []byte {
	t.Helper()
	b, err := signRotation(old, next, at)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func FuzzOpenRotation(f *testing.F) {
	now := time.Unix(1_800_000_000, 0)
	good, _ := signRotation(keyOf(1), keyOf(2), now)
	f.Add(good)
	f.Add([]byte(`{"v":1}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		o, n, err := OpenRotation(b, now)
		if err == nil && (len(o) != ed25519.PublicKeySize || len(n) != ed25519.PublicKeySize || o.Equal(n)) {
			t.Fatal("accepted a broken statement")
		}
	})
}

func TestRepinAndCommit(t *testing.T) {
	ctx := t.Context()
	a, b := newService(t, "Home"), newService(t, "Office")
	if err := a.putServer(ctx, dbServer(b, RoleMember)); err != nil {
		t.Fatal(err)
	}
	if err := b.putServer(ctx, dbServer(a, RoleMain)); err != nil {
		t.Fatal(err)
	}
	oldA := a.PublicKey()
	stmt, err := a.Rotate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := a.Rotate(ctx); !bytes.Equal(again, stmt) {
		t.Fatal("a second rotation while one waits")
	}
	stranger := newService(t, "Evil")
	if err := b.Repin(ctx, stmt, stranger.PublicKey()); !errors.Is(err, ErrRotation) {
		t.Fatalf("repin from another sender: %v", err)
	}
	evil, _ := stranger.Rotate(ctx)
	if err := b.Repin(ctx, evil, stranger.PublicKey()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a stranger's rotation: %v", err)
	}
	var pending []byte
	reached := 0
	b.OnChange(func() { reached++ })
	if err := b.Repin(ctx, stmt, oldA); err != nil {
		t.Fatal(err)
	}
	if err := b.Repin(ctx, stmt, oldA); err != nil {
		t.Fatalf("a repeated repin: %v", err)
	}
	if reached != 0 {
		t.Fatalf("changes %d before Changed", reached)
	}
	if err := a.CommitRotation(ctx, append(pending, 'x')); !errors.Is(err, ErrNoChange) {
		t.Fatalf("commit of another statement: %v", err)
	}
	var got ed25519.PrivateKey
	a.OnRekey(func(k ed25519.PrivateKey) { got = k })
	if err := a.CommitRotation(ctx, stmt); err != nil {
		t.Fatal(err)
	}
	if a.PublicKey().Equal(oldA) || !got.Public().(ed25519.PublicKey).Equal(a.PublicKey()) {
		t.Fatal("the key did not change")
	}
	if _, ok := a.PendingRotation(); ok {
		t.Fatal("still pending")
	}
	list, _ := b.Servers(ctx)
	if len(list) != 1 || list[0].ID != a.ID() {
		t.Fatalf("b pins %+v, a is %s", list, a.ID())
	}
	seed, err := a.q.GetEndpoint(ctx)
	if err != nil || !bytes.Equal(seed, a.private().Seed()) {
		t.Fatal("the new key is not stored")
	}
	if err := b.Unpin(ctx, stmt); err != nil {
		t.Fatal(err)
	}
	oldID, _ := id.EncodeID(oldA)
	if list, _ := b.Servers(ctx); list[0].ID != oldID {
		t.Fatal("unpin did not go back")
	}
}

func dbServer(s *Service, role string) db.PutServerParams {
	return db.PutServerParams{PublicKey: s.PublicKey(), Name: "x", Role: role, Epoch: 1, AddedAt: 1}
}
