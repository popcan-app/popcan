package totp

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // RFC 6238 TOTP is defined over HMAC-SHA1; authenticator apps expect it
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

var ErrSecret = errors.New("totp: invalid secret")

const (
	Period    = 30
	Digits    = 6
	maxSecret = 256
)

func ParseSecret(s string) ([]byte, error) {
	if len(s) > 2048 {
		return nil, ErrSecret
	}
	s = strings.TrimSpace(s)
	if strings.HasPrefix(strings.ToLower(s), "otpauth://") {
		u, err := url.Parse(s)
		if err != nil {
			return nil, ErrSecret
		}
		s = u.Query().Get("secret")
	}
	s = strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "=", "").Replace(s))
	if s == "" || len(s) > maxSecret {
		return nil, ErrSecret
	}
	b, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(s)
	if err != nil || len(b) < 10 {
		return nil, ErrSecret
	}
	return b, nil
}

func Code(secret []byte, at time.Time) (code string, issuedAt time.Time) {
	step := at.Unix() / Period
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step)) //nolint:gosec // step is a positive Unix step count
	m := hmac.New(sha1.New, secret)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", v%1_000_000), time.Unix(step*Period, 0)
}
