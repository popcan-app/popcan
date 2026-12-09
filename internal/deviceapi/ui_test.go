package deviceapi_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

func TestDecodeUIChanged(t *testing.T) {
	for _, c := range []struct {
		name, in string
		want     deviceapi.UIChanged
		ok       bool
	}{
		{"window", `{"display":3,"windowId":7,"package":"com.greenleaf.example","kind":"window"}`, deviceapi.UIChanged{Display: 3, Package: "com.greenleaf.example", Kind: "window"}, true},
		{"content", `{"display":0,"windowId":1,"kind":"content"}`, deviceapi.UIChanged{Kind: "content"}, true},
		{"unknown kind", `{"display":0,"kind":"scroll"}`, deviceapi.UIChanged{}, false},
		{"negative display", `{"display":-1,"kind":"window"}`, deviceapi.UIChanged{}, false},
		{"display as string", `{"display":"1","kind":"window"}`, deviceapi.UIChanged{}, false},
		{"not json", `{`, deviceapi.UIChanged{}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := deviceapi.DecodeUIChanged([]byte(c.in))
			if (err == nil) != c.ok || got != c.want {
				t.Fatalf("%+v %v", got, err)
			}
		})
	}
}

func FuzzDecodeUIChanged(f *testing.F) {
	f.Add([]byte(`{"display":3,"windowId":7,"package":"p","kind":"window"}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		u, err := deviceapi.DecodeUIChanged(data)
		if err == nil && (u.Display < 0 || len(u.Package) > 255) {
			t.Fatalf("%+v", u)
		}
	})
}
