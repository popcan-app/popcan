package deviceapi_test

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestAppControlAgainstFake(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := t.Context()
	if _, err := c.Launch(ctx, deviceapi.LaunchRequest{Package: "com.example.notes"}); err != nil {
		t.Fatal(err)
	}
	ps, err := c.Running(ctx, "")
	if err != nil || !deviceapi.RunningPackages(ps)["com.example.notes"] {
		t.Fatal(ps, err)
	}
	apps, err := c.Apps(ctx, false)
	if err != nil || !apps[0].Running {
		t.Fatal(apps, err)
	}
	if err := c.StopApp(ctx, "com.example.notes"); err != nil {
		t.Fatal(err)
	}
	if ps, _ := c.Running(ctx, "com.example.notes"); len(ps) != 0 {
		t.Fatal(ps)
	}
	if err := c.ClearAppCache(ctx, "com.example.notes"); err != nil {
		t.Fatal(err)
	}
	if err := c.ClearAppData(ctx, "com.example.notes"); err != nil || srv.State().Cleared["com.example.notes"] != "data" {
		t.Fatal(err, srv.State().Cleared)
	}
	if err := c.StopApp(ctx, "com.example.missing"); deviceapi.Code(err) != "not_found" {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "x", "../etc", "com.example.a b", "com.example.\u202e"} {
		if err := c.ClearAppData(ctx, bad); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Fatal(bad, err)
		}
		if _, err := c.Running(ctx, bad); bad != "" && !errors.Is(err, deviceapi.ErrInvalid) {
			t.Fatal(bad, err)
		}
	}
}

func TestRunningPackagesDropsHostileNames(t *testing.T) {
	got := deviceapi.RunningPackages([]deviceapi.Process{{Packages: []string{"com.example.ok", "bad name", "../x"}}})
	if len(got) != 1 || !got["com.example.ok"] {
		t.Fatal(got)
	}
}
