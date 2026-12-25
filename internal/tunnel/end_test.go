package tunnel

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
)

func TestATokenThatExpiredLeavesTheTunnelUp(t *testing.T) {
	t.Parallel()
	r := setUp(t)
	if err := r.Connect(t.Context(), choice); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"expired_token-for-the-tests", ""} {
		r.cloud.see(func() {
			if token == "" {
				r.cloud.breaks = "GET /zones/"
			}
		})
		if err := r.Disconnect(t.Context(), token, false); !errors.Is(err, ErrToken) && !errors.Is(err, ErrUnreachable) {
			t.Fatal(err)
		}
		if _, ok := r.key(t.Context()); !ok || r.state(t).State != StateConnecting {
			t.Fatal("the helper would not run any more")
		}
	}
}

func TestAPagesAddressThatWasNotTouchedStays(t *testing.T) {
	t.Parallel()
	r := setUp(t)
	_ = r.settings.Set(t.Context(), "server.pagesOrigin", "https://old.example.org")
	if err := r.Connect(t.Context(), Choice{Token: goodToken, Zone: zoneID, Panel: "popcan"}); err != nil {
		t.Fatal(err)
	}
	_ = r.settings.Set(t.Context(), "server.pagesOrigin", "")
	if err := r.Disconnect(t.Context(), "", false); err != nil {
		t.Fatal(err)
	}
	if at := r.settings.Get(t.Context(), "server.pagesOrigin"); at != "" {
		t.Fatal(at)
	}
}

type lateRuntime struct {
	far net.Conn
}

func (*lateRuntime) Prepare(context.Context) error { return nil }
func (*lateRuntime) Sweep(context.Context) error   { return nil }
func (l *lateRuntime) Run(ctx context.Context, _ string, carry func(context.Context, io.ReadWriteCloser) error) error {
	near, far := net.Pipe()
	l.far = far
	go func() { _ = carry(context.WithoutCancel(ctx), near) }()
	return errors.New("ended")
}

func TestLateWordOfAnEndedHelperCountsAsNothing(t *testing.T) {
	t.Parallel()
	r := setUp(t)
	if err := r.Connect(t.Context(), choice); err != nil {
		t.Fatal(err)
	}
	l := &lateRuntime{}
	r.d.Runtime = l
	r.once(t.Context(), tunnelKey)
	defer func() { _ = l.far.Close() }()
	var p http.Protocols
	p.SetUnencryptedHTTP2(true)
	tr := &http.Transport{Protocols: &p, DialContext: func(context.Context, string, string) (net.Conn, error) { return l.far, nil }}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://popcan/ready/2", nil)
	res, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if st := r.state(t); st.State != StateConnecting || st.Problem == "" {
		t.Fatalf("%+v", st)
	}
}
