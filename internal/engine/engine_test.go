package engine

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNegotiate(t *testing.T) {
	for minimum, want := range map[string]string{
		"":      "/v1.43",
		"1.24":  "/v1.43",
		"1.40":  "/v1.43",
		"1.43":  "/v1.43",
		"1.44":  "/v1.44",
		"1.52":  "/v1.52",
		"2.0":   "/v1.43",
		"1.x":   "/v1.43",
		"1.999": "/v1.43",
		"1":     "/v1.43",
	} {
		if got := negotiate(minimum); got != want {
			t.Errorf("negotiate(%q) = %q, want %q", minimum, got, want)
		}
	}
}

func TestAnEngineThatNeverAnswersItsVersionProbeIsUnavailable(t *testing.T) {
	release := make(chan struct{})
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	t.Cleanup(hs.Close)
	t.Cleanup(func() { close(release) })
	old := probeTimeout
	probeTimeout = 50 * time.Millisecond
	t.Cleanup(func() { probeTimeout = old })

	e := New(hs.URL)
	done := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := e.base(context.Background())
			done <- err
		}()
	}
	for range 2 {
		select {
		case err := <-done:
			if !errors.Is(err, ErrUnavailable) {
				t.Fatalf("base = %v, want unavailable", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("base still waits on an engine that never answers")
		}
	}
}

func TestUnframe(t *testing.T) {
	framed := "\x01\x00\x00\x00\x00\x00\x00\x03one\x02\x00\x00\x00\x00\x00\x00\x03two"
	for in, want := range map[string]string{
		"": "", "plain": "plain", framed: "onetwo", framed[:len(framed)-1]: "onetw", framed + "rest": "onetwo",
		"\x01\x00\x00\x00\xff\xff\xff\xffshort": "short",
	} {
		if got := string(Unframe([]byte(in))); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func FuzzUnframe(f *testing.F) {
	f.Add([]byte("\x01\x00\x00\x00\x00\x00\x00\x03one"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if out := Unframe(b); len(out) > len(b) {
			t.Fatal("more came out than went in")
		}
	})
}
