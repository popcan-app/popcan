package wire

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"strings"
	"time"
)

// Term says who is the main machine: the highest number is. Proof shows that whoever made it holds the main key.
type Term struct {
	Number int64  `json:"number"`
	Proof  string `json:"proof"`
}

func (t Term) Check() error {
	if t.Number <= 0 || !word(t.Proof, 128) {
		return ErrMessage
	}
	return nil
}

// Machine is the one that made the term, empty when it does not say. Only a term that was proven says so.
func (t Term) Machine() string {
	machine, _, _ := strings.Cut(t.Proof, ".")
	if !ValidMachine(machine) {
		return ""
	}
	return machine
}

// NextTerm is the term of a machine that becomes the main one.
func NextTerm(last int64, now time.Time) int64 { return max(last+1, now.Unix()) }

// Prove is the term of the machine that holds the main key.
func (p PrivateKey) Prove(number int64, machine string) Term {
	return Term{Number: number, Proof: machine + "." + base64.RawURLEncoding.EncodeToString(p.seal(number, machine))}
}

// Proves says that the term was made with this key. A machine that helps can make up a number, but not this.
func (p PrivateKey) Proves(t Term) bool {
	machine, seal, ok := strings.Cut(t.Proof, ".")
	got, err := base64.RawURLEncoding.DecodeString(seal)
	return ok && err == nil && !p.IsZero() && t.Number > 0 && ValidMachine(machine) && hmac.Equal(got, p.seal(t.Number, machine))
}

func (p PrivateKey) seal(number int64, machine string) []byte {
	if p.open == nil {
		return nil
	}
	b := p.open()
	key, err := hkdf.Key(sha256.New, b[:], nil, "popcan main term", sha256.Size)
	if err != nil {
		return nil
	}
	h := hmac.New(sha256.New, key)
	h.Write([]byte(strconv.FormatInt(number, 10) + "\x00" + machine))
	return h.Sum(nil)
}
