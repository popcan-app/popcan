package oidc

import "net/url"

var WayBack = wayBack

func Read(app string, v url.Values) (string, error) {
	q, err := read(app, v)
	return q.back, err
}
