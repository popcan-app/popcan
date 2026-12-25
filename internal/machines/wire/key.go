package wire

import (
	"crypto/ecdh"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
)

const (
	hidden  = "[secret]"
	keyText = 44
)

// Key is the public key of a machine.
type Key [32]byte

func ParseKey(s string) (Key, error) {
	b, err := base64.StdEncoding.Strict().DecodeString(s)
	if len(s) != keyText || err != nil || len(b) != 32 || Key(b).IsZero() {
		return Key{}, ErrMessage
	}
	return Key(b), nil
}

func (k Key) IsZero() bool { return k == Key{} }

func (k Key) String() string { return base64.StdEncoding.EncodeToString(k[:]) }

// Hex is the form the WireGuard library takes.
func (k Key) Hex() string { return hex.EncodeToString(k[:]) }

func (k Key) MarshalText() ([]byte, error) { return []byte(k.String()), nil }

func (k *Key) UnmarshalText(b []byte) error {
	got, err := ParseKey(string(b))
	if err != nil {
		return err
	}
	*k = got
	return nil
}

// PrivateKey never prints itself. The bytes are behind a function because fmt reads unexported fields.
type PrivateKey struct{ open func() [32]byte }

func privateKey(b [32]byte) PrivateKey {
	b[0] &= 248
	b[31] = b[31]&127 | 64
	return PrivateKey{open: func() [32]byte { return b }}
}

func NewPrivateKey(random io.Reader) (PrivateKey, error) {
	var b [32]byte
	if _, err := io.ReadFull(random, b[:]); err != nil {
		return PrivateKey{}, err
	}
	return privateKey(b), nil
}

func ParsePrivateKey(s string) (PrivateKey, error) {
	b, err := base64.StdEncoding.Strict().DecodeString(s)
	if len(s) != keyText || err != nil || len(b) != 32 {
		return PrivateKey{}, ErrMessage
	}
	return privateKey([32]byte(b)), nil
}

func (p PrivateKey) IsZero() bool { return p.open == nil }

// Open is the key as text, for the file or the Stash that keeps it.
func (p PrivateKey) Open() string {
	if p.open == nil {
		return ""
	}
	b := p.open()
	return base64.StdEncoding.EncodeToString(b[:])
}

// OpenHex is the form the WireGuard library takes.
func (p PrivateKey) OpenHex() string {
	if p.open == nil {
		return ""
	}
	b := p.open()
	return hex.EncodeToString(b[:])
}

func (p PrivateKey) Public() Key {
	if p.open == nil {
		return Key{}
	}
	b := p.open()
	k, err := ecdh.X25519().NewPrivateKey(b[:])
	if err != nil {
		return Key{}
	}
	return Key(k.PublicKey().Bytes())
}

func (PrivateKey) String() string               { return hidden }
func (PrivateKey) Format(f fmt.State, _ rune)   { _, _ = io.WriteString(f, hidden) }
func (PrivateKey) MarshalJSON() ([]byte, error) { return json.Marshal(hidden) }
