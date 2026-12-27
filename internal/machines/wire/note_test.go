package wire

import (
	"crypto/rand"
	"testing"
)

func TestOnlyTheMainKeyMakesANote(t *testing.T) {
	t.Parallel()
	key, err := NewPrivateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	other, err := NewPrivateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const machine = "m_aaaaaaaaaaaaaaaa"
	n := MainNote{Term: key.Prove(7, machine), Panels: []string{"http://192.0.2.4:8080"}, Phone: PhoneNumber{Data: "d", Number: 3}}
	raw, err := key.SealNote(n)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := key.OpenNote(raw); err != nil || got.Term != n.Term || got.Phone != n.Phone || len(got.Panels) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if other.NoteName() == key.NoteName() {
		t.Error("two Popcans share a name")
	}
	if _, err := other.OpenNote(raw); err == nil {
		t.Error("a note of another Popcan is believed")
	}
	raw[len(raw)-1] ^= 1
	if _, err := key.OpenNote(raw); err == nil {
		t.Error("a changed note is believed")
	}
	n.Term = other.Prove(9, machine)
	if raw, err = key.SealNote(n); err != nil {
		t.Fatal(err)
	}
	if _, err := key.OpenNote(raw); err == nil {
		t.Error("a term nobody proved is believed")
	}
	if _, err := (PrivateKey{}).SealNote(n); err == nil {
		t.Error("a note without a key")
	}
}
