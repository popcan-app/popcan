package config

import (
	"errors"
	"testing"
)

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		data    string
		listen  string
		off     bool
		noStats bool
		wantErr bool
	}{
		{name: "defaults", env: nil, data: DefaultData, listen: DefaultListen},
		{name: "set", env: map[string]string{EnvData: "/srv/p", EnvListen: "127.0.0.1:9000"}, data: "/srv/p", listen: "127.0.0.1:9000"},
		{name: "popcan.app on", env: map[string]string{EnvAppLink: "on"}, data: DefaultData, listen: DefaultListen},
		{name: "popcan.app off", env: map[string]string{EnvAppLink: "off"}, data: DefaultData, listen: DefaultListen, off: true, noStats: true},
		{name: "popcan.app without statistics", env: map[string]string{EnvAppLink: "no-statistics"}, data: DefaultData, listen: DefaultListen, noStats: true},
		{name: "popcan.app unclear", env: map[string]string{EnvAppLink: "0"}, wantErr: true},
		{name: "bad listen", env: map[string]string{EnvListen: "nope"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Load(func(k string) string { return tt.env[k] })
			if tt.wantErr {
				if !errors.Is(err, ErrInvalid) {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if c.DataDir != tt.data || c.Listen != tt.listen || c.AppLinkOff != tt.off || c.StatisticsOff != tt.noStats {
				t.Fatalf("got %+v", c)
			}
		})
	}
}

func TestPagesAreOnePortUp(t *testing.T) {
	for listen, want := range map[string]string{":8080": ":8081", "127.0.0.1:9000": "127.0.0.1:9001", "[::1]:80": "[::1]:81", ":0": ":0", ":65535": "", ":http": "", "nope": ""} {
		got, err := Config{Listen: listen}.PagesListen()
		if got != want || (err != nil) != (want == "") {
			t.Errorf("%s: %q %v", listen, got, err)
		}
	}
}

func TestAppsAreTwoPortsUp(t *testing.T) {
	for listen, want := range map[string]string{":8080": ":8082", "127.0.0.1:9000": "127.0.0.1:9002", ":0": ":0", ":65534": "", "nope": ""} {
		got, err := Config{Listen: listen}.AppsListen()
		if got != want || (err != nil) != (want == "") {
			t.Errorf("%s: %q %v", listen, got, err)
		}
	}
}
