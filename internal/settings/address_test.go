package settings

import (
	"errors"
	"testing"
)

func TestAddressesOfTheServer(t *testing.T) {
	t.Parallel()
	for key, tt := range map[string]struct{ good, bad []string }{
		"server.origin": {
			good: []string{"", "https://panel.example", "https://Panel.example/", "https://panel.example:8443", "http://192.0.2.10:8080", "http://[2001:db8::1]:8080"},
			bad:  []string{"panel.example", "ftp://panel.example", "https://", "https://panel.example/app", "https://me@panel.example", "https://panel.example?x", "https://panel.example#x", "https://panel.example:", "https://pa nel.example", "https://a_b.example", "https://%zz"},
		},
		"server.pagesOrigin": {
			good: []string{"", "https://pages.example", "https://pages.example:8443/", "http://pages.localhost:8081", "http://Pages.LOCALHOST"},
			bad:  []string{"http://pages.example", "http://localhost:8081", "http://.localhost", "http://pages.localhost.example", "http://notlocalhost", "http://127.0.0.1:8081", "https://192.0.2.10", "https://[2001:db8::1]:8443", "pages.example", "https://pages.example/x"},
		},
		"server.appsOrigin": {
			good: []string{"", "https://apps.example", "https://example:8443", "http://apps.localhost:8082"},
			bad:  []string{"http://apps.example", "https://192.0.2.10", "https://*.apps.example", "https://apps.example/x"},
		},
		"server.proxy": {
			good: []string{"", "192.0.2.7", "2001:db8::7", "::ffff:192.0.2.7"},
			bad:  []string{"192.0.2.0/24", "0.0.0.0", "::", "proxy.example", "192.0.2.7:80", "fe80::1%eth0", "224.0.0.1", "192.0.2.7,192.0.2.8"},
		},
	} {
		def := defOf(t, key)
		if !def.Owner {
			t.Errorf("%s may be changed by a token", key)
		}
		for _, v := range tt.good {
			if err := def.Validate(v); err != nil {
				t.Errorf("%s refuses %q", key, v)
			}
		}
		for _, v := range tt.bad {
			if err := def.Validate(v); !errors.Is(err, ErrInvalid) {
				t.Errorf("%s takes %q", key, v)
			}
		}
	}
}

func defOf(t *testing.T, key string) Def {
	t.Helper()
	for _, d := range Builtin {
		if d.Key == key {
			return d
		}
	}
	t.Fatalf("no setting %s", key)
	return Def{}
}
