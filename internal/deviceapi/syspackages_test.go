package deviceapi_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func systemState() deviceapitest.State {
	st := deviceapitest.Default()
	st.Features = append(st.Features, deviceapi.FeatureSystemPackages, deviceapi.FeatureSignatures)
	body := []byte("apk bytes")
	sum := sha256.Sum256(body)
	st.System.APKs = map[string]deviceapi.Package{hex.EncodeToString(sum[:]): {Package: "org.example.services", VersionCode: 7, VersionName: "0.7"}}
	st.System.Signatures.Available = true
	return st
}

func waitEvent(t *testing.T, c *deviceapi.Client, name string) deviceapi.Event {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case ev := <-c.Events():
			if ev.Name == name {
				return ev
			}
		case <-timeout:
			t.Fatal("no event", name)
		}
	}
}

func TestSystemPackagesAgainstFake(t *testing.T) {
	srv := deviceapitest.New(systemState())
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := t.Context()
	body := []byte("apk bytes")
	if _, err := deviceapi.Upload(ctx, srv.UploadPipe(), deviceapi.UploadHeader{ID: "svc", Name: "svc.apk", Size: int64(len(body))}, bytes.NewReader(body)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Install(ctx, deviceapi.InstallRequest{Uploads: []string{"svc"}, Target: "vendor"}); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := c.Install(ctx, deviceapi.InstallRequest{Uploads: []string{"svc"}, Target: deviceapi.TargetSystem}); err != nil {
		t.Fatal(err)
	}
	o, err := deviceapi.DecodePackageOutcome(waitEvent(t, c, "packages.installed").Data)
	if err != nil || o.Target != deviceapi.TargetSystem || o.SystemID == "" || !o.RebootRequired || o.Package != "org.example.services" || o.VersionCode != 7 {
		t.Fatal(o, err)
	}
	sys, err := c.SystemPackages(ctx)
	if err != nil || !sys.RebootRequired || len(sys.Packages) != 1 || sys.Packages[0].State != "pending-install" {
		t.Fatal(sys, err)
	}
	if _, err := c.SetSignatures(ctx, true, []string{"org.example.missing"}); deviceapi.Code(err) != "not_found" {
		t.Fatal(err)
	}
	if _, err := c.SetSignatures(ctx, true, []string{"bad name"}); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := c.RemoveSystemPackage(ctx, "../x"); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatal(err)
	}
	r, err := c.RemoveSystemPackage(ctx, "org.example.services")
	if err != nil || r.State != "dropped" {
		t.Fatal(r, err)
	}
	if _, err := c.RemoveSystemPackage(ctx, "org.example.services"); deviceapi.Code(err) != "not_found" {
		t.Fatal(err)
	}
}

func TestSystemPackagesBoot(t *testing.T) {
	st := systemState()
	st.System.Packages = []deviceapi.SystemPackage{{ID: "sys-1", Package: "org.example.services", State: "pending-install", VersionCode: 7}}
	srv := deviceapitest.New(st)
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := t.Context()
	sys, err := c.SystemPackages(ctx)
	if err != nil || sys.RebootRequired || sys.Packages[0].State != "active" || !sys.Packages[0].Privileged {
		t.Fatal(sys, err)
	}
	sig, err := c.SetSignatures(ctx, true, []string{"org.example.services"})
	if err != nil || !sig.Enabled || sig.Active || !sig.RestartRequired {
		t.Fatal(sig, err)
	}
	if p, ok := sig.Find("org.example.services"); !ok || !p.Chosen || !p.Granted || p.Installed == nil || !*p.Installed {
		t.Fatal(sig)
	}
	srv2 := deviceapitest.New(srv.State())
	c2, err := deviceapi.New(ctx, srv2.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	sig, err = c2.Signatures(ctx)
	if err != nil || !sig.Active || sig.RestartRequired {
		t.Fatal(sig, err)
	}
	r, err := c2.RemoveSystemPackage(ctx, "org.example.services")
	if err != nil || r.State != "pending-remove" || !r.RebootRequired {
		t.Fatal(r, err)
	}
	if sig, err = c2.SetSignatures(ctx, false, nil); err != nil || sig.Enabled || !sig.RestartRequired {
		t.Fatal(sig, err)
	}
	srv3 := deviceapitest.New(srv2.State())
	if st := srv3.State(); len(st.System.Packages) != 0 || st.System.Signatures.Active || st.System.Boots != 3 {
		t.Fatal(st.System)
	}
}

func TestDecodeSystemReplies(t *testing.T) {
	long := strings.Repeat("x", 1000)
	cases := []struct {
		name, in string
		n        int
		err      bool
	}{
		{"ok", `{"packages":[{"id":"a","package":"org.example.b","state":"active","versionCode":3},{"package":"org.example.a","state":"pending-install"}],"rebootRequired":true}`, 2, false},
		{"bad entries dropped", `{"packages":[{"package":"bad name","state":"active"},{"package":"org.example.a","state":"weird"},{"package":"org.example.a","state":"active"},{"package":"org.example.a","state":"active"}]}`, 1, false},
		{"long text cut", `{"packages":[{"package":"org.example.a","state":"active","label":"` + long + `","versionCode":-5}]}`, 1, false},
		{"not json", `[`, 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := deviceapi.DecodeSystemPackages([]byte(c.in))
			if (err != nil) != c.err || len(got.Packages) != c.n {
				t.Fatal(got, err)
			}
			for _, p := range got.Packages {
				if len(p.Label) > 256 || p.VersionCode < 0 {
					t.Fatal(p)
				}
			}
		})
	}
	if _, err := deviceapi.DecodeSystemRemoval([]byte(`{"package":"org.example.other","state":"dropped"}`), "org.example.a"); !errors.Is(err, deviceapi.ErrProtocol) {
		t.Fatal(err)
	}
	sig, err := deviceapi.DecodeSignatureState([]byte(`{"available":true,"enabled":true,"packages":[{"package":"org.example.b","granted":true},{"package":"no"},{"package":"org.example.b"}]}`))
	if err != nil || len(sig.Packages) != 1 || !sig.Packages[0].Granted {
		t.Fatal(sig, err)
	}
}

func FuzzDecodeSystemPackages(f *testing.F) {
	f.Add([]byte(`{"packages":[{"id":"a","package":"org.example.b","state":"active","versionCode":3}],"rebootRequired":true}`))
	f.Add([]byte(`{"available":true,"packages":[{"package":"org.example.b","chosen":true}]}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		if sys, err := deviceapi.DecodeSystemPackages(b); err == nil {
			if len(sys.Packages) > deviceapi.MaxSystemPackages {
				t.Fatal("cap")
			}
			for _, p := range sys.Packages {
				if !deviceapi.ValidPackage(p.Package) || p.VersionCode < 0 {
					t.Fatal(p)
				}
			}
		}
		if sig, err := deviceapi.DecodeSignatureState(b); err == nil {
			for _, p := range sig.Packages {
				if !deviceapi.ValidPackage(p.Package) {
					t.Fatal(p)
				}
			}
		}
		_, _ = deviceapi.DecodeSystemRemoval(b, "org.example.b")
	})
}

func TestPackageInfoSigners(t *testing.T) {
	good := strings.Repeat("ab", 32)
	cases := []struct {
		name    string
		reply   map[string]any
		upload  string
		signers []string
		err     error
	}{
		{"clean", map[string]any{"package": "org.example.services", "versionCode": 7, "signers": []string{good}}, "svc", []string{good}, nil},
		{"junk signers dropped", map[string]any{"package": "org.example.services", "versionCode": -1, "signers": []string{"XYZ", good + "00", good}}, "svc", []string{good}, nil},
		{"bad package", map[string]any{"package": "../x", "signers": []string{good}}, "svc", nil, deviceapi.ErrProtocol},
		{"bad upload id", nil, "../svc", nil, deviceapi.ErrInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := deviceapitest.New(systemState())
			srv.Handle("packages.info", func(*deviceapitest.Call) (any, error) { return c.reply, nil })
			cl, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer cl.Close()
			info, err := cl.PackageInfo(t.Context(), c.upload)
			if !errors.Is(err, c.err) || strings.Join(info.Signers, ",") != strings.Join(c.signers, ",") || info.VersionCode < 0 {
				t.Fatal(info, err)
			}
		})
	}
}
