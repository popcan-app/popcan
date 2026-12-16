package signin

import (
	"bytes"
	"crypto/ecdh"
	"crypto/hpke"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
)

const (
	sealLabel     = "popcan sign-in v1"
	encLen        = 65
	maxCiphertext = 64 << 10
)

// Sealed is what a card sends: HPKE (RFC 9180) base mode with DHKEM(P-256, HKDF-SHA256), HKDF-SHA256 and AES-128-GCM.
type Sealed struct {
	Enc        string `json:"enc"`
	Ciphertext string `json:"ciphertext"`
}

func newKey() (private, public []byte, err error) {
	k, err := hpke.DHKEM(ecdh.P256()).GenerateKey()
	if err != nil {
		return nil, nil, err
	}
	private, err = k.Bytes()
	return private, k.PublicKey().Bytes(), err
}

// sealInfo binds a message to the request, the place and the fields its form showed: each part after its length.
func sealInfo(id, app, site string, fields []string) []byte {
	var b bytes.Buffer
	for _, p := range append([]string{sealLabel, id, app, site}, fields...) {
		_ = binary.Write(&b, binary.BigEndian, uint32(len(p)))
		b.WriteString(p)
	}
	return b.Bytes()
}

func openSealed(private, info []byte, s Sealed) (map[string]string, error) {
	enc, err1 := base64.RawURLEncoding.Strict().DecodeString(s.Enc)
	ct, err2 := base64.RawURLEncoding.Strict().DecodeString(s.Ciphertext)
	if err1 != nil || err2 != nil || len(enc) != encLen || len(ct) > maxCiphertext {
		return nil, ErrPlain
	}
	k, err := hpke.DHKEM(ecdh.P256()).NewPrivateKey(private)
	if err != nil {
		return nil, ErrStorage
	}
	b, err := hpke.Open(k, hpke.HKDFSHA256(), hpke.AES128GCM(), info, append(enc, ct...))
	if err != nil {
		return nil, ErrPlain
	}
	var out map[string]string
	if json.Unmarshal(b, &out) != nil {
		return nil, ErrInvalid
	}
	return out, nil
}
