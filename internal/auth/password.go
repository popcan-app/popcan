package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"

	"github.com/popcan-app/popcan/internal/auth/internal/cost"
)

const (
	argonKeyLen = 32
	minPassword = 10
	maxPassword = 1024
)

func HashPassword(pw string) (string, error) {
	c := cost.Now()
	return hashWith(pw, c.Time, c.Memory, c.Threads)
}

func hashWith(pw string, time, memory uint32, threads uint8) (string, error) {
	if len(pw) < minPassword || len(pw) > maxPassword {
		return "", ErrWeakPassword
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(pw), salt, time, memory, threads, argonKeyLen)
	b := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", memory, time, threads, b.EncodeToString(salt), b.EncodeToString(key)), nil
}

func CheckPassword(encoded, pw string) bool {
	if len(pw) > maxPassword {
		return false
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil || m > 1<<20 || t == 0 || t > 16 || p == 0 {
		return false
	}
	b := base64.RawStdEncoding
	salt, err := b.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := b.DecodeString(parts[5])
	if err != nil || len(want) == 0 || len(want) > 64 {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}
