package devices_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
)

func spec() devices.Spec {
	return devices.Spec{ID: "d1abc", Name: "Phone", Kind: devices.Phone, SidecarToken: strings.Repeat("t", 40)}
}

func TestSpecValidate(t *testing.T) {
	if err := spec().Validate(); err != nil {
		t.Fatal(err)
	}
	bad := []func(*devices.Spec){
		func(s *devices.Spec) { s.ID = "" },
		func(s *devices.Spec) { s.ID = "D1" },
		func(s *devices.Spec) { s.ID = "1abc" },
		func(s *devices.Spec) { s.ID = "a/b" },
		func(s *devices.Spec) { s.ID = strings.Repeat("a", 33) },
		func(s *devices.Spec) { s.Name = " " },
		func(s *devices.Spec) { s.Name = strings.Repeat("я", 65) },
		func(s *devices.Spec) { s.Name = "a\nb" },
		func(s *devices.Spec) { s.Name = "a\u202eb" },
		func(s *devices.Spec) { s.Kind = "watch" },
		func(s *devices.Spec) { s.Resources.MemoryMiB = 512 },
		func(s *devices.Spec) { s.Resources.CPUMillis = -1 },
		func(s *devices.Spec) { s.SidecarToken = "short" },
		func(s *devices.Spec) { s.Identity = map[string]string{"unknown": "x"} },
		func(s *devices.Spec) { s.Identity = map[string]string{"model": "x\ny"} },
		func(s *devices.Spec) { s.Identity = map[string]string{"device": "a b"} },
		func(s *devices.Spec) { s.Identity = map[string]string{"wifi_mac": "02:00:00:12:34"} },
		func(s *devices.Spec) { s.Identity = map[string]string{"wifi_mac": "02-00-00-12-34-56"} },
		func(s *devices.Spec) { s.Identity = map[string]string{"model": ""} },
		func(s *devices.Spec) { s.Identity = map[string]string{"model": strings.Repeat("m", 129)} },
	}
	for i, f := range bad {
		s := spec()
		f(&s)
		if err := s.Validate(); !errors.Is(err, devices.ErrInvalid) {
			t.Fatalf("case %d accepted", i)
		}
	}
}

func TestIdentityEnvIsSorted(t *testing.T) {
	env := devices.IdentityEnv(map[string]string{"wifi_mac": "02:00:00:12:34:56", "model": "Pixel Test", "brand": "example"})
	want := []string{"POPCAN_BRAND=example", "POPCAN_MODEL=Pixel Test", "POPCAN_WIFI_MAC=02:00:00:12:34:56"}
	if strings.Join(env, ",") != strings.Join(want, ",") {
		t.Fatal(env)
	}
	if len(devices.IdentityKeys()) != 18 {
		t.Fatal(devices.IdentityKeys())
	}
}

func FuzzValidIdentity(f *testing.F) {
	f.Add("model", "Pixel 8a")
	f.Add("wifi_mac", "02:00:00:12:34:56")
	f.Fuzz(func(t *testing.T, k, v string) {
		if devices.ValidIdentity(map[string]string{k: v}) {
			for _, e := range devices.IdentityEnv(map[string]string{k: v}) {
				if strings.ContainsAny(e, "\n\r\x00") {
					t.Fatal("control character in env")
				}
			}
		}
	})
}
