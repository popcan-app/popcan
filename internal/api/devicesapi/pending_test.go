package devicesapi

import (
	"net/http"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestATouchOfUnknownOutcomeIsNotReportedAsDone(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	dev := e.p.Device(e.running())
	for _, m := range []struct{ method, path, body string }{
		{"input.tap", "tap", `{"x":1,"y":2}`},
		{"input.swipe", "swipe", `{"x1":1,"y1":2,"x2":3,"y2":4}`},
	} {
		for _, c := range []struct {
			name  string
			reply any
			err   error
			want  int
		}{
			{"landed", map[string]bool{"queued": true}, nil, http.StatusNoContent},
			{"pending", map[string]bool{"queued": true, "pending": true}, nil, http.StatusAccepted},
			{"done", nil, nil, http.StatusNoContent},
			{"refused", nil, &deviceapi.Error{Code: "rejected"}, http.StatusConflict},
		} {
			dev.Handle(m.method, func(*deviceapitest.Call) (any, error) { return c.reply, c.err })
			if code, body := e.Do(http.MethodPost, "/api/v1/device/displays/0/"+m.path, m.body); code != c.want {
				t.Errorf("%s %s: %d %s, want %d", m.path, c.name, code, body, c.want)
			}
		}
	}
}
