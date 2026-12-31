package push

import (
	"crypto/ecdh"
	"net/netip"
	"net/url"
	"strings"
)

const maxEndpoint = 1024

// Subscription is what a browser says of itself: where its push service takes notices, and the keys they are encrypted with.
type Subscription struct {
	Endpoint string `json:"endpoint" maxLength:"1024"`
	Key      string `json:"key" maxLength:"100" doc:"The browser's public key, p256dh, in base64url"`
	Secret   string `json:"secret" maxLength:"40" doc:"The browser's auth secret in base64url"`
}

type target struct {
	endpoint    string
	key, secret []byte
}

// parse takes only what can be the address of a push service. Where its name leads is checked when a connection opens.
func parse(s Subscription) (target, error) {
	if len(s.Endpoint) > maxEndpoint {
		return target{}, ErrInvalid
	}
	u, err := url.Parse(s.Endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Opaque != "" || u.Port() != "" && u.Port() != "443" {
		return target{}, ErrInvalid
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if _, err := netip.ParseAddr(host); err == nil || !strings.Contains(host, ".") || strings.HasSuffix(u.Host, ":") {
		return target{}, ErrInvalid
	}
	key, err := b64.DecodeString(strings.TrimRight(s.Key, "="))
	if err != nil {
		return target{}, ErrInvalid
	}
	if _, err := ecdh.P256().NewPublicKey(key); err != nil {
		return target{}, ErrInvalid
	}
	secret, err := b64.DecodeString(strings.TrimRight(s.Secret, "="))
	if err != nil || len(secret) != authSize {
		return target{}, ErrInvalid
	}
	return target{endpoint: u.String(), key: key, secret: secret}, nil
}
