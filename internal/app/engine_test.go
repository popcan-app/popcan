package app

import (
	"log/slog"
	"testing"
)

func TestEveryPartReachesTheEngineOfTheSettings(t *testing.T) {
	a := bridgeApp(t)
	engine := a.engineConfig()
	if c := engine(t.Context()); c.Socket != "/run/podman/podman.sock" || c.Log != a.Log || c.Log == slog.Default() {
		t.Fatalf("%+v", c)
	}
	for k, v := range map[string]string{"docker.socket": "/run/other.sock", "devices.network": "one", "devices.uplinkNetwork": "two"} {
		if err := a.Settings.Set(t.Context(), k, v); err != nil {
			t.Fatal(err)
		}
	}
	if c := a.phoneNetworks(t.Context(), engine(t.Context())); c.Socket != "/run/other.sock" || c.Network != "one" || c.Uplink != "two" {
		t.Fatalf("%+v", c)
	}
}
