package serverapps_test

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/oidc"
	"github.com/popcan-app/popcan/internal/serverapps"
)

// arrangesNotBuilt goes once there is an arranger.
var arrangesNotBuilt = []serverapps.JobKind{serverapps.Arrange}

func TestNothingIsArrangedYet(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.server()
	r.serve()
	r.installed(version("1"))
	if _, err := r.m.SignInOf(t.Context(), app); !errors.Is(err, oidc.ErrOff) {
		t.Error(err)
	}
	if _, err := r.m.Arrange(t.Context(), app, serverapps.ServerAppArrange{}, owner); !errors.Is(err, serverapps.ErrNotBuilt) {
		t.Error(err)
	}
	if _, err := r.m.Arrange(t.Context(), "nobody", serverapps.ServerAppArrange{}, serverapps.By{}); !errors.Is(err, serverapps.ErrNotFound) {
		t.Error(err)
	}
	if err := r.m.Seen(t.Context(), app, "http://192.168.1.20:8101"); err != nil {
		t.Error(err)
	}
	if d, err := r.m.Get(t.Context(), app); err != nil || d.OneSignIn != nil {
		t.Errorf("%+v %v", d.OneSignIn, err)
	}
}
