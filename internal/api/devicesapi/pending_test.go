package devicesapi

import (
	"net/http"
	"strings"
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
		{"input.key", "key", `{"code":4}`},
	} {
		for _, c := range []struct {
			name  string
			wait  bool
			reply any
			err   error
			want  int
		}{
			{"reached a window", false, map[string]bool{"queued": true}, nil, http.StatusAccepted},
			{"pending", false, map[string]bool{"queued": true, "pending": true}, nil, http.StatusAccepted},
			{"nothing said", false, nil, nil, http.StatusAccepted},
			{"done", true, nil, nil, http.StatusNoContent},
			{"refused", false, nil, &deviceapi.Error{Code: "rejected"}, http.StatusConflict},
			{"refused after a wait", true, nil, &deviceapi.Error{Code: "rejected"}, http.StatusConflict},
		} {
			dev.Handle(m.method, func(*deviceapitest.Call) (any, error) { return c.reply, c.err })
			body := m.body
			if c.wait {
				body = strings.TrimSuffix(body, "}") + `,"wait":true}`
			}
			code, answer := e.Do(http.MethodPost, "/api/v1/device/displays/0/"+m.path, body)
			if code != c.want || c.err != nil && strings.Contains(answer, `\"wait\"`) == c.wait {
				t.Errorf("%s %s: %d %s, want %d", m.path, c.name, code, answer, c.want)
			}
		}
	}
}
