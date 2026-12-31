package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"net/url"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	recordSize = 4096
	saltSize   = 16
	authSize   = 16
	pointSize  = 65
	// headSize is the salt, the size of a record, the length of the key and the key.
	headSize = saltSize + 4 + 1 + pointSize
	tagSize  = 16
	padTo    = 512
	// maxPlain leaves room for the padding in the 4096 bytes every push service takes.
	maxPlain = 3072

	tokenLife = 12 * time.Hour
	subject   = "https://popcan.app"
)

var (
	b64      = base64.RawURLEncoding
	errLarge = errors.New("push: the notice is too large")
)

// seal encrypts for one browser as RFC 8291 says. Its length tells no more than a multiple of padTo.
func seal(to *ecdh.PublicKey, secret, plain []byte) ([]byte, error) {
	own, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, saltSize)
	_, _ = rand.Read(salt)
	return sealWith(own, salt, to, secret, plain, padTo-len(plain)%padTo)
}

func sealWith(own *ecdh.PrivateKey, salt []byte, to *ecdh.PublicKey, secret, plain []byte, pad int) ([]byte, error) {
	if len(plain) > maxPlain || pad < 1 {
		return nil, errLarge
	}
	shared, err := own.ECDH(to)
	if err != nil {
		return nil, err
	}
	from := own.PublicKey().Bytes()
	ikm, err := hkdf.Key(sha256.New, shared, secret, "WebPush: info\x00"+string(to.Bytes())+string(from), 32)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, headSize+len(plain)+pad+tagSize)
	out = append(out, salt...)
	out = binary.BigEndian.AppendUint32(out, recordSize)
	out = append(out, pointSize)
	out = append(out, from...)
	record := make([]byte, len(plain)+pad)
	copy(record, plain)
	record[len(plain)] = 2
	return gcm.Seal(out, nonce, record, nil), nil
}

func newKey() (*ecdsa.PrivateKey, error) { return ecdsa.GenerateKey(elliptic.P256(), rand.Reader) }

func publicOf(k *ecdsa.PrivateKey) (string, error) {
	b, err := k.PublicKey.Bytes()
	return b64.EncodeToString(b), err
}

func keyText(k *ecdsa.PrivateKey) (string, error) {
	b, err := k.Bytes()
	return b64.EncodeToString(b), err
}

func parseKey(text string) (*ecdsa.PrivateKey, error) {
	b, err := b64.DecodeString(text)
	if err != nil {
		return nil, err
	}
	return ecdsa.ParseRawPrivateKey(elliptic.P256(), b)
}

// authorization is the proof of RFC 8292 for one push service.
func authorization(k *ecdsa.PrivateKey, public, endpoint string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", ErrInvalid
	}
	t, err := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
		"aud": u.Scheme + "://" + u.Host, "exp": now.Add(tokenLife).Unix(), "sub": subject,
	}).SignedString(k)
	if err != nil {
		return "", err
	}
	return "vapid t=" + t + ", k=" + public, nil
}
