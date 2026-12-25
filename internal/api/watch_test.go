package api_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAnOpenStreamEndsWhenItsTimeIsUp(t *testing.T) {
	t.Parallel()
	for name, sign := range map[string]func(*testing.T, *apitest.Env) (http.Header, func(*testing.T)){
		"a session": func(t *testing.T, e *apitest.Env) (http.Header, func(*testing.T)) {
			token := e.Owner()
			s, err := e.Store.Q.GetSession(t.Context(), auth.HashToken(token))
			if err != nil {
				t.Fatal(err)
			}
			return http.Header{"Authorization": {"Bearer " + token}}, func(t *testing.T) {
				if n, err := e.Store.Q.ExtendSession(t.Context(), db.ExtendSessionParams{ExpiresAt: 1, TokenHash: s.TokenHash, ExpiresAt_2: 0}); err != nil || n != 1 {
					t.Fatal(n, err)
				}
			}
		},
		"a token": func(t *testing.T, e *apitest.Env) (http.Header, func(*testing.T)) {
			_, token, _, err := e.Auth.CreateOwnerToken(t.Context(), "reader", []string{"devices.read"}, 2*time.Second, auth.ModeDev)
			if err != nil {
				t.Fatal(err)
			}
			return http.Header{"Authorization": {"Bearer " + token}}, func(*testing.T) {}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := apitest.New(t)
			open, ended := make(chan struct{}), make(chan struct{})
			e.API.Mux.Handle("/api/raw", e.API.Raw("devices.read", func(_ http.ResponseWriter, r *http.Request) {
				close(open)
				<-r.Context().Done()
				close(ended)
			}))
			e.Start()
			h, end := sign(t, e)
			go func() {
				req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, e.Server.URL+"/api/raw", nil)
				req.Header = h
				if res, err := e.Server.Client().Do(req); err == nil {
					_ = res.Body.Close()
				}
			}()
			<-open
			go e.API.Watch(t.Context(), 20*time.Millisecond)
			select {
			case <-ended:
				t.Fatal("a stream with time left ended")
			case <-time.After(100 * time.Millisecond):
			}
			end(t)
			select {
			case <-ended:
			case <-time.After(10 * time.Second):
				t.Fatal("the stream goes on")
			}
		})
	}
}
