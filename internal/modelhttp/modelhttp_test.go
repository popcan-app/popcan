package modelhttp_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/modelhttp"
)

var locals = map[string]bool{
	"http://127.0.0.1:11434": true, "http://localhost:11434/v1": true, "http://[::1]:80": true, "http://10.1.2.3": true,
	"http://192.168.0.2/v1": true, "http://172.16.0.9": true, "http://[fd00::1]": true, "http://ollama:11434": true,
	"http://nas.local": true, "http://nas.lan.": true, "https://box.home.arpa": true, "http://X.LAN": true,
	"": false, "https://api.openai.com/v1": false, "http://8.8.8.8": false, "http://172.32.0.1": false,
	"http://169.254.169.254": false, "http://[fe80::1]": false, "http://0.0.0.0": false, "http://evil.com/.local": false,
	"http://local.example.com": false, "http://[::ffff:8.8.8.8]": false, "http://127.0.0.1.example.com": false, "::": false,
}

func TestLocal(t *testing.T) {
	for base, want := range locals {
		if modelhttp.Local(base) != want {
			t.Errorf("%q: local is %v", base, !want)
		}
	}
}

func FuzzLocal(f *testing.F) {
	for base := range locals {
		f.Add(base)
	}
	f.Fuzz(func(t *testing.T, base string) {
		if !modelhttp.Local(base) {
			return
		}
		u, err := url.Parse(base)
		if err != nil {
			t.Fatal(err)
		}
		if a, err := netip.ParseAddr(u.Hostname()); err == nil && !a.Unmap().IsPrivate() && !a.Unmap().IsLoopback() {
			t.Fatalf("%q passes as local", base)
		}
	})
}

func post(t *testing.T, base, target string, most int64) (string, error) {
	t.Helper()
	b, _, err := modelhttp.Post(t.Context(), modelhttp.New(base, 5*time.Second), modelhttp.Request{URL: target, Header: map[string]string{"X-Key": "k"}, Type: "text/plain", Body: []byte("hi"), Max: most}, nil)
	return string(b), err
}

func TestAddresses(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()
	if out, err := post(t, srv.URL, srv.URL, 10); err != nil || out != "ok" {
		t.Fatal(out, err)
	}
	if _, err := post(t, "", srv.URL, 10); !errors.Is(err, modelhttp.ErrAddress) || hits != 1 {
		t.Fatal("an official address that points home was reached:", err)
	}
	for _, target := range []string{"http://169.254.169.254/latest/meta-data", "http://0.0.0.0:1", "http://[fe80::1]:1", "http://224.0.0.1:1", "http://[fd00:ec2::254]:1", "http://100.100.100.200:1", "http://[64:ff9b::a9fe:a9fe]:1"} {
		for _, base := range []string{target, "http://nas.lan", "https://models.example.com", ""} {
			if _, err := post(t, base, target, 10); !errors.Is(err, modelhttp.ErrAddress) {
				t.Errorf("%s through a client for %q: %v", target, base, err)
			}
		}
	}
	for _, base := range []string{"http://nas.lan", "http://ollama:11434", "http://localhost"} {
		if _, err := post(t, base, "http://192.0.2.7:9", 10); !errors.Is(err, modelhttp.ErrAddress) {
			t.Errorf("a connection marked local left the home network through %q: %v", base, err)
		}
	}
}

func TestProxySettingsAreIgnored(t *testing.T) {
	tr, ok := modelhttp.New("", time.Second).Transport.(*http.Transport)
	if !ok || tr.Proxy != nil {
		t.Fatal("a proxy would see the keys and choose the address")
	}
}

func TestSizeAndTime(t *testing.T) {
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			select {
			case <-r.Context().Done():
			case <-stop:
			}
			return
		}
		_, _ = io.WriteString(w, strings.Repeat("a", 100))
	}))
	defer srv.Close()
	defer close(stop)
	if out, err := post(t, srv.URL, srv.URL, 100); err != nil || len(out) != 100 {
		t.Fatal(len(out), err)
	}
	if _, err := post(t, srv.URL, srv.URL, 99); !errors.Is(err, modelhttp.ErrAnswer) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if _, _, err := modelhttp.Post(ctx, modelhttp.New(srv.URL, time.Minute), modelhttp.Request{URL: srv.URL + "/slow", Max: 1, Retry: true}, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if _, _, err := modelhttp.Post(t.Context(), modelhttp.New(srv.URL, 30*time.Millisecond), modelhttp.Request{URL: srv.URL + "/slow", Max: 1}, nil); err == nil {
		t.Fatal("the client's own deadline is not kept")
	}
}

func TestRetries(t *testing.T) {
	codes := []int{429, 503, 200}
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if string(b) != "hi" {
			t.Errorf("body %q on try %d", b, hits)
		}
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(codes[min(hits, len(codes)-1)])
		hits++
	}))
	defer srv.Close()
	call := func(retry bool) error {
		_, _, err := modelhttp.Post(t.Context(), modelhttp.New(srv.URL, time.Second), modelhttp.Request{URL: srv.URL, Body: []byte("hi"), Max: 9, Retry: retry}, nil)
		return err
	}
	if err := call(true); err != nil || hits != 3 {
		t.Fatal(hits, err)
	}
	hits = 0
	if err := call(false); !errors.Is(err, modelhttp.ErrRate) || hits != 1 {
		t.Fatal(hits, err)
	}
}
