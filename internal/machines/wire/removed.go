package wire

import (
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"strconv"
)

// AskRemoved is the question of a machine whether it was removed. Proof shows that it holds the key.
type AskRemoved struct {
	Key   Key    `json:"key"`
	Nonce string `json:"nonce"`
	Proof string `json:"proof"`
}

// Removed is the only answer: yes. Proof shows that the main machine gave it to this question.
type Removed struct {
	Term  int64  `json:"term"`
	Proof string `json:"proof"`
}

func (a AskRemoved) Check() error {
	if a.Key.IsZero() || !word(a.Nonce, 64) || !word(a.Proof, 64) {
		return ErrMessage
	}
	return nil
}

func (r Removed) Check() error {
	if r.Term <= 0 || !word(r.Proof, 64) {
		return ErrMessage
	}
	return nil
}

// AskRemoved is a new question to the machine with the main key.
func (p PrivateKey) AskRemoved(main Key, random io.Reader) (AskRemoved, error) {
	b := make([]byte, 32)
	if _, err := io.ReadFull(random, b); err != nil {
		return AskRemoved{}, err
	}
	a := AskRemoved{Key: p.Public(), Nonce: base64.RawURLEncoding.EncodeToString(b)}
	a.Proof = p.between(main, a.Key, main, "ask", a.Nonce)
	if a.Proof == "" {
		return AskRemoved{}, ErrMessage
	}
	return a, nil
}

// Asks says that whoever asks holds the key it names. p is the main key.
func (p PrivateKey) Asks(a AskRemoved) bool {
	return len(a.Nonce) == 43 && sealed(a.Proof, p.between(a.Key, a.Key, p.Public(), "ask", a.Nonce))
}

// SayRemoved answers a question of a machine that was removed.
func (p PrivateKey) SayRemoved(a AskRemoved, term int64) Removed {
	return Removed{Term: term, Proof: p.between(a.Key, a.Key, p.Public(), "removed", a.Nonce+"\x00"+strconv.FormatInt(term, 10))}
}

// WasRemoved says that the answer is one of the main machine to this question. p is the key of the machine that asked.
func (p PrivateKey) WasRemoved(main Key, a AskRemoved, r Removed) bool {
	return sealed(r.Proof, p.between(main, a.Key, main, "removed", a.Nonce+"\x00"+strconv.FormatInt(r.Term, 10)))
}

func sealed(got, want string) bool { return want != "" && hmac.Equal([]byte(got), []byte(want)) }

// between seals words with what only the holders of the two keys know.
func (p PrivateKey) between(other, asks, main Key, kind, words string) string {
	if p.open == nil {
		return ""
	}
	b := p.open()
	mine, err := ecdh.X25519().NewPrivateKey(b[:])
	if err != nil {
		return ""
	}
	theirs, err := ecdh.X25519().NewPublicKey(other[:])
	if err != nil {
		return ""
	}
	shared, err := mine.ECDH(theirs)
	if err != nil {
		return ""
	}
	key, err := hkdf.Key(sha256.New, shared, append(asks[:], main[:]...), "popcan removed "+kind, sha256.Size)
	if err != nil {
		return ""
	}
	h := hmac.New(sha256.New, key)
	h.Write([]byte(words))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}
