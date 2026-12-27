package wire

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
)

// MainNote is what the main server leaves in a place that another server of the same Popcan may read too.
type MainNote struct {
	Term Term `json:"term"`
	// Panels are where the server that wrote it is found.
	Panels []string    `json:"panels"`
	Phone  PhoneNumber `json:"phone"`
}

// PhoneNumber is the highest number a phone was given, by its data.
type PhoneNumber struct {
	Data   string `json:"data"`
	Number int64  `json:"number"`
}

func (n MainNote) Check() error {
	if len(n.Panels) > MaxAddresses || slices.ContainsFunc(n.Panels, func(a string) bool { return !word(a, 512) }) || !word(n.Phone.Data, 128) || n.Phone.Number < 0 {
		return ErrMessage
	}
	return n.Term.Check()
}

// NoteName is that of the note of this Popcan in a place, which says nothing to anybody else.
func (p PrivateKey) NoteName() string {
	return "popcan-main-" + hex.EncodeToString(p.derived("popcan main note name", 16))
}

func (p PrivateKey) derived(what string, size int) []byte {
	if p.open == nil {
		return nil
	}
	b := p.open()
	key, err := hkdf.Key(sha256.New, b[:], nil, what, size)
	if err != nil {
		return nil
	}
	return key
}

func (p PrivateKey) noteSeal() (cipher.AEAD, error) {
	block, err := aes.NewCipher(p.derived("popcan main note", sha256.Size))
	if err != nil {
		return nil, ErrMessage
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// SealNote closes a note with the main key: nobody else can make or read one.
func (p PrivateKey) SealNote(n MainNote) ([]byte, error) {
	b, err := json.Marshal(n)
	if err != nil {
		return nil, err
	}
	a, err := p.noteSeal()
	if err != nil {
		return nil, err
	}
	return a.Seal(nil, nil, b, nil), nil
}

func (p PrivateKey) OpenNote(raw []byte) (MainNote, error) {
	var n MainNote
	a, err := p.noteSeal()
	if err != nil {
		return n, err
	}
	b, err := a.Open(nil, nil, raw, nil)
	if err != nil || json.Unmarshal(b, &n) != nil || n.Check() != nil || !p.Proves(n.Term) {
		return MainNote{}, ErrMessage
	}
	return n, nil
}
