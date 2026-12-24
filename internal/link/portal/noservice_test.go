package portal_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/contracts/contractstest"

	"github.com/popcan-app/popcan/internal/link"
	"github.com/popcan-app/popcan/internal/link/portal"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

func site(t *testing.T, h http.HandlerFunc) (*link.Service, *bytes.Buffer) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	client := portal.New(contractstest.Epoch)
	client.HTTP.Transport = srv.Client().Transport
	var log bytes.Buffer
	return link.New(link.Options{
		Q: st.Q, Root: contractstest.Public(contractstest.RootKey()), Fetch: client, Now: contractstest.Epoch,
		Log:      slog.New(slog.NewTextHandler(&log, nil)),
		Switches: func(context.Context) link.Switches { return link.Switches{Enabled: true, News: true, Portal: srv.URL} },
	}), &log
}

func TestASiteWithoutTheServiceIsNoFailure(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"sent to the front page": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", http.StatusFound) },
		"not found":              http.NotFound,
		"a page for every path": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<!doctype html><title>Coming soon</title>"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			svc, log := site(t, h)
			err := svc.Refresh(t.Context())
			if !errors.Is(err, link.ErrNoService) {
				t.Fatalf("refresh: %v", err)
			}
			if got := svc.Status(t.Context()).LastError; got != "no-service" {
				t.Fatalf("last error %q", got)
			}
			if log.Len() != 0 {
				t.Fatalf("logged %s", log)
			}
			if d := link.NextDelay(6*time.Hour, err, 1); d != 6*time.Hour {
				t.Fatalf("asks again after %v", d)
			}
		})
	}
	svc, log := site(t, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "broken", http.StatusBadGateway) })
	if err := svc.Refresh(t.Context()); !errors.Is(err, link.ErrFetch) || !strings.Contains(log.String(), "unreachable") {
		t.Fatalf("an outage: %v, log %q", err, log)
	}
}

func TestAServiceThatGoesAwayIsAnOutage(t *testing.T) {
	w := newWorld(t)
	if err := w.svc.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	gone := httptest.NewTLSServer(http.RedirectHandler("/", http.StatusFound))
	t.Cleanup(gone.Close)
	w.rec.next = gone.Client().Transport
	w.sw.Portal = gone.URL
	if err := w.svc.Refresh(t.Context()); !errors.Is(err, link.ErrFetch) {
		t.Fatalf("got %v", err)
	}
}
