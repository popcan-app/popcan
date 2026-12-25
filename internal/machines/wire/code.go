package wire

import (
	"crypto/hkdf"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strings"
	"time"
)

const (
	CodeLives = 15 * time.Minute

	codePrefix = "PCJ1"
	codeHalf   = 10
	maxCode    = 80
)

var (
	ErrCode = errors.New("wire: not a code")

	codeText = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)
	codeRead = strings.NewReplacer("-", "", " ", "", "O", "0", "I", "1", "L", "1")
)

// Code lets one machine join: 80 random bits, and the first 80 bits of the hash of the main machine's key. It never
// prints itself.
type Code struct{ open func() [2 * codeHalf]byte }

func newCode(b [2 * codeHalf]byte) Code { return Code{open: func() [2 * codeHalf]byte { return b }} }

func NewCode(random io.Reader, main Key) (Code, error) {
	var b [2 * codeHalf]byte
	if _, err := io.ReadFull(random, b[:codeHalf]); err != nil {
		return Code{}, err
	}
	sum := sha256.Sum256(main[:])
	copy(b[codeHalf:], sum[:])
	return newCode(b), nil
}

func ParseCode(s string) (Code, error) {
	if len(s) > maxCode {
		return Code{}, ErrCode
	}
	rest, ok := strings.CutPrefix(strings.ToUpper(strings.TrimSpace(s)), codePrefix+"-")
	if !ok {
		return Code{}, ErrCode
	}
	rest = codeRead.Replace(rest)
	b, err := codeText.DecodeString(rest)
	if len(rest) != codeText.EncodedLen(2*codeHalf) || err != nil || len(b) != 2*codeHalf {
		return Code{}, ErrCode
	}
	return newCode([2 * codeHalf]byte(b)), nil
}

func (c Code) bytes() [2 * codeHalf]byte {
	if c.open == nil {
		return [2 * codeHalf]byte{}
	}
	return c.open()
}

func (c Code) IsZero() bool { return c.open == nil }

// Open is the text the owner copies.
func (c Code) Open() string {
	b := c.bytes()
	text := codeText.EncodeToString(b[:])
	var out strings.Builder
	out.WriteString(codePrefix)
	for i := 0; i < len(text); i += 4 {
		out.WriteString("-" + text[i:i+4])
	}
	return out.String()
}

// Fits says that the code was made by the machine that holds main. Without it somebody else answered.
func (c Code) Fits(main Key) bool {
	b, sum := c.bytes(), sha256.Sum256(main[:])
	return c.open != nil && subtle.ConstantTimeCompare(b[codeHalf:], sum[:codeHalf]) == 1
}

// Hash names the code where it must not be readable.
func (c Code) Hash() string {
	b := c.bytes()
	sum := sha256.Sum256(append([]byte("popcan machine code\x00"), b[:]...))
	return hex.EncodeToString(sum[:])
}

func (c Code) derive(main Key, info string, n int) []byte {
	b := c.bytes()
	out, err := hkdf.Key(sha256.New, b[:codeHalf], main[:], info, n)
	if err != nil {
		return make([]byte, n)
	}
	return out
}

// Key is the temporary key both sides make from the code. It opens the tunnel for JoinPath and nothing else.
func (c Code) Key(main Key) PrivateKey {
	return privateKey([32]byte(c.derive(main, "popcan join key", 32)))
}

// Address is where the machine is in the tunnel while it joins.
func (c Code) Address(main Key) netip.Addr {
	b, a := c.derive(main, "popcan join address", 2), joining.Addr().As4()
	a[2] |= b[0] & 127
	a[3] = b[1]
	return netip.AddrFrom4(a)
}

func (Code) String() string               { return hidden }
func (Code) Format(f fmt.State, _ rune)   { _, _ = io.WriteString(f, hidden) }
func (Code) MarshalJSON() ([]byte, error) { return json.Marshal(hidden) }
