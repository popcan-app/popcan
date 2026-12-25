package deviceapi_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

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
			srv := deviceapitest.New(deviceapitest.Default())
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
