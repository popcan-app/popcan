package link

import (
	"errors"
	"net/url"
	"strings"
)

var ErrOrigin = errors.New("link: invalid portal origin")

func Origin(portal string) (string, error) {
	u, err := url.Parse(portal)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", ErrOrigin
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !loopback(u.Hostname())) {
		return "", ErrOrigin
	}
	return u.Scheme + "://" + u.Host, nil
}

func loopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1" || strings.HasSuffix(host, ".test")
}
