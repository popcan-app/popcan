package app

import (
	"context"
	"net"
	"testing"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

type inwardOf struct {
	oidc.Service
	took []string
}

func (i *inwardOf) Take(_ context.Context, app, service string, c net.Conn) {
	i.took = append(i.took, app+" "+service)
	_ = c.Close()
}

func TestEachWayOfAnAppHasItsOwnTaker(t *testing.T) {
	t.Parallel()
	a, files, asks := &App{}, &inwardOf{}, &inwardOf{}
	if in := a.inwards(); len(in) != 0 {
		t.Fatal(in)
	}
	a.objects.inward = objects.Inwards{spec.WayStorage: files}
	if in := a.inwards(); len(in) != 1 {
		t.Fatal(in)
	}
	a.serverSide.oneSignIn = asks
	for _, way := range []string{spec.WayStorage, spec.WaySignIn} {
		c, _ := net.Pipe()
		a.inwards().Take(t.Context(), "shelf", way, c)
	}
	if len(files.took) != 1 || len(asks.took) != 1 || asks.took[0] != "shelf signin" || len(a.objects.inward) != 1 {
		t.Fatal(files.took, asks.took, a.objects.inward)
	}
}
