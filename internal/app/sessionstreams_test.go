package app

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/api/apitest"
)

func (e *signInEnv) events(token string) chan struct{} {
	e.t.Helper()
	req, _ := http.NewRequestWithContext(e.t.Context(), http.MethodGet, e.srv.URL+"/api/v1/apps/events", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := e.srv.Client().Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		e.t.Fatalf("the stream does not open: %v %v", res, err)
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		defer res.Body.Close()
		for b := make([]byte, 256); ; {
			if _, err := res.Body.Read(b); err != nil {
				return
			}
		}
	}()
	return ended
}

func (e *signInEnv) picture(token string) chan struct{} {
	e.t.Helper()
	ws, res, err := websocket.Dial(e.t.Context(), "ws"+strings.TrimPrefix(e.srv.URL, "http")+"/api/v1/device/displays/0/stream", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
	if err != nil {
		e.t.Fatalf("the picture does not open: %v", err)
	}
	if res.Body != nil {
		_ = res.Body.Close()
	}
	ws.SetReadLimit(-1)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		for {
			if _, _, err := ws.Read(e.t.Context()); err != nil {
				_ = ws.CloseNow()
				return
			}
		}
	}()
	return ended
}

func TestWhatASessionKeepsOpenEndsWithIt(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(e *signInEnv, other string) (int, string){
		"signing out": func(e *signInEnv, other string) (int, string) {
			return e.send(other, http.MethodDelete, "/api/v1/session", "")
		},
		"ending one": func(e *signInEnv, _ string) (int, string) {
			_, list := e.send(e.owner, http.MethodGet, "/api/v1/sessions", "")
			for part := range strings.SplitSeq(list, "{") {
				if strings.Contains(part, `"current":false`) {
					_, id, _ := strings.Cut(part, `"id":"`)
					id, _, _ = strings.Cut(id, `"`)
					return e.send(e.owner, http.MethodDelete, "/api/v1/sessions/"+id, "")
				}
			}
			return 0, "no other session: " + list
		},
		"ending the others": func(e *signInEnv, _ string) (int, string) {
			return e.send(e.owner, http.MethodDelete, "/api/v1/sessions", "")
		},
		"a new password": func(e *signInEnv, _ string) (int, string) {
			return e.send(e.owner, http.MethodPut, "/api/v1/session/password", `{"current":"`+apitest.Password+`","next":"quite another long password"}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newSignInEnv(t)
			other, err := e.a.Auth.Login(t.Context(), "visitor", apitest.Password, "")
			if err != nil {
				t.Fatal(err)
			}
			_, token, err := e.a.Auth.CreateAPIToken(t.Context(), "reader", []string{"devices.read"})
			if err != nil {
				t.Fatal(err)
			}
			gone := map[string]chan struct{}{"events": e.events(other), "picture": e.picture(other)}
			stay := map[string]chan struct{}{"this session": e.events(e.owner), "a token": e.events(token)}
			if code, body := end(e, other); code/100 != 2 {
				t.Fatalf("%d %s", code, body)
			}
			for what, ended := range gone {
				select {
				case <-ended:
				case <-time.After(10 * time.Second):
					t.Errorf("%s of the ended session go on", what)
				}
			}
			for what, ended := range stay {
				select {
				case <-ended:
					t.Errorf("the stream of %s ended too", what)
				default:
				}
			}
		})
	}
}
