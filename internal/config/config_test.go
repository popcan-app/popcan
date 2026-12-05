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
		wantErr bool
	}{
		{name: "defaults", env: nil, data: DefaultData, listen: DefaultListen},
		{name: "set", env: map[string]string{EnvData: "/srv/p", EnvListen: "127.0.0.1:9000"}, data: "/srv/p", listen: "127.0.0.1:9000"},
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
			if c.DataDir != tt.data || c.Listen != tt.listen {
				t.Fatalf("got %+v", c)
			}
		})
	}
}
