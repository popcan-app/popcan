package deviceapi_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

func TestDecodeBrowserClosed(t *testing.T) {
	for _, c := range []struct {
		name string
		data string
		want deviceapi.BrowserClosed
		ok   bool
	}{
		{"closed", `{"display":2,"taskId":41,"reason":"closed"}`, deviceapi.BrowserClosed{Display: 2, TaskID: 41, Reason: "closed"}, true},
		{"gone", `{"display":0,"taskId":7,"reason":"gone","extra":"x"}`, deviceapi.BrowserClosed{Display: 0, TaskID: 7, Reason: "gone"}, true},
		{"unknown reason", `{"display":1,"taskId":1,"reason":"crashed"}`, deviceapi.BrowserClosed{}, false},
		{"no reason", `{"display":1,"taskId":1}`, deviceapi.BrowserClosed{}, false},
		{"negative display", `{"display":-1,"taskId":1,"reason":"gone"}`, deviceapi.BrowserClosed{}, false},
		{"huge display", `{"display":99999999999,"taskId":1,"reason":"gone"}`, deviceapi.BrowserClosed{}, false},
		{"negative task", `{"display":1,"taskId":-4,"reason":"gone"}`, deviceapi.BrowserClosed{}, false},
		{"display as string", `{"display":"1","taskId":1,"reason":"gone"}`, deviceapi.BrowserClosed{}, false},
		{"oversized", `{"display":1,"taskId":1,"reason":"gone","pad":"` + strings.Repeat("a", 5000) + `"}`, deviceapi.BrowserClosed{}, false},
		{"truncated", `{"display":1,"taskId":1,"rea`, deviceapi.BrowserClosed{}, false},
		{"null", `null`, deviceapi.BrowserClosed{}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := deviceapi.DecodeBrowserClosed([]byte(c.data))
			if c.ok != (err == nil) || got != c.want {
				t.Fatalf("%+v %v", got, err)
			}
			if err != nil && !errors.Is(err, deviceapi.ErrProtocol) {
				t.Fatal(err)
			}
		})
	}
}

func FuzzDecodeBrowserClosed(f *testing.F) {
	f.Add([]byte(`{"display":2,"taskId":41,"reason":"closed"}`))
	f.Add([]byte(`{"display":0,"taskId":7,"reason":"gone"}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		b, err := deviceapi.DecodeBrowserClosed(data)
		if err != nil {
			return
		}
		if b.Display < 0 || b.Display > deviceapi.MaxDisplayID || b.TaskID < 0 || (b.Reason != "closed" && b.Reason != "gone") {
			t.Fatalf("%+v", b)
		}
	})
}
