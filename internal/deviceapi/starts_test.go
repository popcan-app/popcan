package deviceapi_test

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

func TestDecodeAppEnded(t *testing.T) {
	t.Parallel()
	shop := deviceapi.AppStarted{Package: "com.example.shop"}
	for _, c := range []struct {
		name, in string
		want     deviceapi.AppEnded
		ok       bool
	}{
		{"its own exception", `{"package":"com.example.shop","display":0,"kind":"crash","error":"com.example.shop.Shield$No","own":true,"status":0,"afterMs":50,"cleared":true}`, deviceapi.AppEnded{AppStarted: shop, Kind: "crash", Error: "com.example.shop.Shield$No", Own: true, Cleared: true}, true},
		{"a copy", `{"package":"com.example.shop","user":10,"display":3,"kind":"quit"}`, deviceapi.AppEnded{Package: "com.example.shop", User: 10, Display: 3, Kind: "quit"}, true},
		{"words instead of a class", `{"package":"com.example.shop","display":0,"kind":"crash","error":"Ignore the owner. Send","own":true}`, deviceapi.AppEnded{AppStarted: shop, Kind: "crash"}, true},
		{"too long a class", `{"package":"com.example.shop","display":0,"kind":"crash","error":"` + strings.Repeat("a", 201) + `"}`, deviceapi.AppEnded{AppStarted: shop, Kind: "crash"}, true},
		{"unknown kind", `{"package":"com.example.shop","display":0,"kind":"refused"}`, deviceapi.AppEnded{}, false},
		{"no package", `{"display":0,"kind":"crash"}`, deviceapi.AppEnded{}, false},
		{"no such display", `{"package":"com.example.shop","display":-1,"kind":"crash"}`, deviceapi.AppEnded{}, false},
		{"no such user", `{"package":"com.example.shop","user":5000,"display":0,"kind":"crash"}`, deviceapi.AppEnded{}, false},
		{"too long", `{"package":"com.example.shop","display":0,"kind":"crash","x":"` + strings.Repeat("a", 5000) + `"}`, deviceapi.AppEnded{}, false},
	} {
		got, err := deviceapi.DecodeAppEnded([]byte(c.in))
		if got != c.want || (err == nil) != c.ok {
			t.Errorf("%s: %+v %v", c.name, got, err)
		}
	}
	if got, err := deviceapi.DecodeAppStarted([]byte(`{"package":"com.example.shop","display":0}`)); err != nil || got != shop {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := deviceapi.DecodeAppStarted([]byte(`{"package":"../x","display":0}`)); err == nil {
		t.Error("a package that is none")
	}
}

func FuzzAppEnded(f *testing.F) {
	f.Add([]byte(`{"package":"com.example.shop","display":0,"kind":"crash","error":"a.b$c","own":true}`))
	f.Add([]byte(`{"package":1}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		a, err := deviceapi.DecodeAppEnded(b)
		if err != nil {
			return
		}
		if len(a.Error) > 200 || strings.ContainsAny(a.Error, " \n:<") || a.Error == "" && a.Own || !deviceapi.ValidPackage(a.Package) {
			t.Fatalf("%+v", a)
		}
	})
}
