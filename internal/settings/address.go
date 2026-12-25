package settings

import (
	"net/netip"
	"net/url"
	"strings"
)

const hostChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-.:"

func webAddress(v string) (*url.URL, error) {
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.User != nil || strings.Trim(u.Path, "/") != "" || strings.ContainsAny(v, "?#") {
		return nil, ErrInvalid
	}
	if name := u.Hostname(); name == "" || strings.Trim(name, hostChars) != "" || strings.HasSuffix(u.Host, ":") {
		return nil, ErrInvalid
	}
	return u, nil
}

func panelAddress(v string) error {
	if v == "" {
		return nil
	}
	_, err := webAddress(v)
	return err
}

// OnThisComputer says whether a name leads every browser to the computer it runs on (RFC 6761).
func OnThisComputer(name string) bool {
	sub, ok := strings.CutSuffix(strings.ToLower(name), ".localhost")
	return ok && sub != ""
}

// pagesAddress takes a name only: a browser gives one IP address the same cookies on every port.
func pagesAddress(v string) error {
	if v == "" {
		return nil
	}
	u, err := webAddress(v)
	if err != nil {
		return err
	}
	if _, err := netip.ParseAddr(u.Hostname()); err == nil || u.Scheme != "https" && !OnThisComputer(u.Hostname()) {
		return ErrInvalid
	}
	return nil
}

func proxyAddress(v string) error {
	if v == "" {
		return nil
	}
	a, err := netip.ParseAddr(v)
	if err != nil || a.Zone() != "" || a.IsUnspecified() || a.IsMulticast() {
		return ErrInvalid
	}
	return nil
}
