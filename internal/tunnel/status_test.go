package tunnel

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
)

func TestAFailedTryStaysUntilOneWorks(t *testing.T) {
	t.Parallel()
	r := setUp(t)
	r.cloud.breaks = "POST /accounts/"
	if err := r.Connect(t.Context(), choice); !errors.Is(err, ErrUnreachable) {
		t.Fatal(err)
	}
	if f := r.state(t).Failed; f == nil || f.Doing != DoingConnect || f.Code != ErrUnreachable.Error() || f.At == 0 {
		t.Fatalf("%+v", f)
	}
	if err := r.Disconnect(t.Context(), "", false); !errors.Is(err, ErrNone) || r.state(t).Failed.Doing != DoingConnect {
		t.Fatalf("nothing to disconnect took the place of the failed try: %v", err)
	}
	r.cloud.breaks = ""
	if err := r.Connect(t.Context(), choice); err != nil {
		t.Fatal(err)
	}
	if st := r.state(t); st.Failed != nil || st.EarlierPanel != "http://192.0.2.7:8080" || st.EarlierPages != "" || st.Doing != "" {
		t.Fatalf("%+v", st)
	}
	r.cloud.breaks = "DELETE /accounts/"
	if err := r.Disconnect(t.Context(), "", false); err == nil {
		t.Fatal("it broke and nobody noticed")
	}
	if f := r.state(t).Failed; f == nil || f.Doing != DoingDisconnect {
		t.Fatalf("%+v", f)
	}
}

func TestTheStatusSaysWhatIsGoingOn(t *testing.T) {
	t.Parallel()
	r := setUp(t)
	for _, doing := range []string{DoingConnect, DoingDisconnect} {
		end, err := r.begin(t.Context(), doing)
		if err != nil {
			t.Fatal(err)
		}
		if st := r.state(t); st.State != StateWorking || st.Doing != doing {
			t.Fatalf("%+v", st)
		}
		if err := r.Connect(t.Context(), choice); !errors.Is(err, ErrWorking) {
			t.Fatal(err)
		}
		end(nil)
	}
}

func TestATakenNameIsNamed(t *testing.T) {
	t.Parallel()
	for host, field := range map[string]string{"popcan.example.com": "body.panel", "pages.example.com": "body.pages"} {
		r := setUp(t)
		r.cloud.records = []entry{{ID: strings.Repeat("9", 32), Type: "A", Name: host, Content: "192.0.2.1"}}
		err := apiErr(r.Connect(t.Context(), choice))
		var coded *api.CodedError
		if !errors.As(err, &coded) || coded.Status != http.StatusConflict || coded.Code != "taken" || len(coded.Errors) != 1 || coded.Errors[0].Location != field {
			t.Fatalf("%s: %+v", host, err)
		}
	}
}

func TestOnlyTheOwnerSeesTheTunnel(t *testing.T) {
	t.Parallel()
	r := setUp(t)
	e := apitest.New(t)
	Register(e.API, r.Service, func(context.Context) error { return nil }, func(context.Context) bool { return true })
	e.Start()
	e.Owner()
	if c, b := e.Do(http.MethodGet, "/api/v1/tunnel", ""); c != http.StatusOK || !strings.Contains(b, `"state":"off"`) {
		t.Fatalf("%d %s", c, b)
	}
	_, e.Token, _ = e.Auth.CreateAPIToken(t.Context(), "agent", []string{"*"})
	if c, _ := e.Do(http.MethodGet, "/api/v1/tunnel", ""); c != http.StatusForbidden {
		t.Fatalf("a token: %d", c)
	}
}
