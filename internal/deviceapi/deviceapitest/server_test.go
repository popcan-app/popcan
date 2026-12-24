package deviceapitest_test

import (
	"bufio"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestServerRepliesInOrderAndRejectsGarbage(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	conn := srv.Pipe()
	defer conn.Close()
	r := bufio.NewReader(conn)
	if l, _ := r.ReadString('\n'); !strings.Contains(l, `"hello"`) {
		t.Fatal(l)
	}
	go func() {
		_, _ = conn.Write([]byte("garbage\n" + `{"id":1,"method":"ping"}` + "\n" + `{"id":2,"method":"nope"}` + "\n"))
	}()
	for _, want := range []string{"bad_request", `"id":1,"ok":true`, "unknown_method"} {
		if l, _ := r.ReadString('\n'); !strings.Contains(l, want) {
			t.Fatalf("got %s want %s", l, want)
		}
	}
	if got := srv.Calls(); len(got) != 2 || got[0] != "ping" {
		t.Fatal(got)
	}
}

func TestTheHelloComesBeforeAnyEvent(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				srv.Emit("notification.posted", map[string]any{})
			}
		}
	}()
	for range 500 {
		conn := srv.Pipe()
		l, err := bufio.NewReader(conn).ReadString('\n')
		if err != nil || !strings.Contains(l, `"hello"`) {
			t.Errorf("first came %q %v", l, err)
		}
		_ = conn.Close()
	}
	close(stop)
	<-done
}

func TestHandlerOverrideAndState(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	srv.Handle("display.screenshot", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "unsupported"} })
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Screenshot(t.Context(), 0, 0); deviceapi.Code(err) != "unsupported" {
		t.Fatal(err)
	}
	st := srv.State()
	st.Apps = nil
	srv.SetState(st)
	apps, _ := c.Apps(t.Context(), false)
	if len(apps) != 0 {
		t.Fatal(apps)
	}
}

func TestUploadRejectsBadHeader(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	conn := srv.UploadPipe()
	defer conn.Close()
	go func() { _, _ = conn.Write([]byte(`{"id":"../x","size":1}` + "\n")) }()
	l, _ := bufio.NewReader(conn).ReadString('\n')
	if !strings.Contains(l, "bad_params") {
		t.Fatal(l)
	}
}
