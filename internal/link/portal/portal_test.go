package portal

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/contractstest"
)

func TestOrigin(t *testing.T) {
	tests := []struct {
		in, want string
		ok       bool
	}{
		{"https://popcan.app", "https://popcan.app", true},
		{"https://popcan.app/", "https://popcan.app", true},
		{"http://127.0.0.1:8080", "http://127.0.0.1:8080", true},
		{"http://portal.test", "http://portal.test", true},
		{"http://popcan.app", "", false},
		{"https://popcan.app/x", "", false},
		{"https://user@popcan.app", "", false},
		{"https://popcan.app?x=1", "", false},
		{"ftp://popcan.app", "", false},
		{"", "", false},
		{"popcan.app", "", false},
	}
	for _, tc := range tests {
		got, err := origin(tc.in)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("origin(%q) = %q, %v", tc.in, got, err)
		}
	}
}

func TestAgainstEdge(t *testing.T) {
	edge := contractstest.NewEdge(contractstest.Config{})
	srv := httptest.NewServer(edge)
	t.Cleanup(srv.Close)
	c := New(contractstest.Epoch)
	ctx := t.Context()

	if _, err := c.Bundle(ctx, srv.URL); !errors.Is(err, ErrStatus) {
		t.Fatalf("empty edge: %v", err)
	}
	raw, err := contractstest.Seal(contractstest.Bundle(4))
	if err != nil {
		t.Fatal(err)
	}
	edge.SetBundle(4, raw)
	got, err := c.Bundle(ctx, srv.URL)
	if err != nil || string(got) != string(raw) {
		t.Fatalf("bundle: %v", err)
	}

	me, err := contractstest.Identity(1)
	if err != nil {
		t.Fatal(err)
	}
	st, err := contractstest.Seal(contractstest.State(me.ID(), 1))
	if err != nil {
		t.Fatal(err)
	}
	edge.SetState(me.ID(), st)
	got, err = c.State(ctx, srv.URL, me)
	if err != nil || string(got) != string(st) {
		t.Fatalf("state: %v", err)
	}
	other, _ := contractstest.Identity(2)
	if got, err := c.State(ctx, srv.URL, other); err != nil || got != nil {
		t.Fatalf("no state yet: %v", err)
	}
}

func TestTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", bundle.MaxEnvelope+10)))
	}))
	t.Cleanup(srv.Close)
	if _, err := New(contractstest.Epoch).Bundle(t.Context(), srv.URL); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("got %v", err)
	}
}
