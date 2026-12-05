package totp

import (
	"testing"
	"time"
)

func TestRFC6238Vectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	for _, c := range []struct {
		at   int64
		want string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1234567890, "005924"},
		{2000000000, "279037"},
	} {
		got, issued := Code(secret, time.Unix(c.at, 0))
		if got != c.want || issued.Unix() != c.at/30*30 {
			t.Errorf("at %d: %s want %s", c.at, got, c.want)
		}
	}
}

func TestParseSecret(t *testing.T) {
	for _, c := range []struct {
		in string
		ok bool
	}{
		{"JBSWY3DPEHPK3PXP", true},
		{"jbsw y3dp ehpk 3pxp", true},
		{"otpauth://totp/Example:me@example.com?secret=JBSWY3DPEHPK3PXP&issuer=Example", true},
		{"", false},
		{"JBSW", false},
		{"not base32!", false},
		{"otpauth://totp/x?issuer=Example", false},
	} {
		if _, err := ParseSecret(c.in); (err == nil) != c.ok {
			t.Errorf("ParseSecret(%q): %v", c.in, err)
		}
	}
}

func FuzzParseSecret(f *testing.F) {
	f.Add("JBSWY3DPEHPK3PXP")
	f.Add("otpauth://totp/a?secret=JBSWY3DPEHPK3PXP")
	f.Add("%%%")
	f.Fuzz(func(t *testing.T, s string) {
		b, err := ParseSecret(s)
		if err == nil {
			code, _ := Code(b, time.Unix(0, 0))
			if len(code) != Digits {
				t.Fatalf("code %q", code)
			}
		}
	})
}
