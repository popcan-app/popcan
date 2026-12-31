package oidc_test

import (
	"net"
	"net/url"
	"strconv"
	"testing"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestTheIssuerIsWhereAppsReachPopcan(t *testing.T) {
	u, err := url.Parse(oidc.Issuer)
	if err != nil || u.Host != net.JoinHostPort(spec.PopcanHost, strconv.Itoa(oidc.Port)) {
		t.Fatal(u, err)
	}
	var s oidc.Service
	var _ objects.Inward = s
}
