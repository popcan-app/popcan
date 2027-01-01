package podman

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestTheHeadOfALargePageIsEnough(t *testing.T) {
	t.Parallel()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Host != "notes.example" || q.Header.Get("X-Forwarded-Proto") != "https" {
			w.WriteHeader(http.StatusForbidden)
		}
		for range 32 {
			_, _ = io.WriteString(w, strings.Repeat("x", 64<<10))
		}
		w.(http.Flusher).Flush()
		if q.URL.Path == "/endless" {
			<-q.Context().Done()
		}
	}))
	defer s.Close()
	for path, want := range map[string]int{"/": 200, "/endless": 200} {
		c, err := net.Dial("tcp", s.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		if got := status(t.Context(), c, "notes.example", path, map[string]string{"X-Forwarded-Proto": "https"}); got != want {
			t.Errorf("%s: %d", path, got)
		}
		_ = c.Close()
	}
}

func TestAPageThatStillLoadsIsNotReady(t *testing.T) {
	t.Parallel()
	for status, want := range map[int]bool{0: false, 200: true, 302: true, 401: true, 404: true, 500: true, 502: false, 503: false, 504: false} {
		if ready(status) != want {
			t.Errorf("%d: %v", status, !want)
		}
	}
}

func TestTheInnerHostIsForAPageThatRefusesItsVisitors(t *testing.T) {
	t.Parallel()
	const outer, port, bare = "192.0.2.1:8101", "localhost:8080", "localhost"
	for name, x := range map[string]struct {
		says map[string]int
		host string
		sure bool
	}{
		"takes everybody":           {map[string]int{outer: 200}, "", true},
		"leads to a sign-in":        {map[string]int{outer: 302}, "", true},
		"knows localhost":           {map[string]int{outer: 401, port: 200}, port, true},
		"knows it without the port": {map[string]int{outer: 421, port: 403, bare: 200}, bare, true},
		"wants a password":          {map[string]int{outer: 401, port: 401, bare: 401}, "", true},
		"refuses the proxy":         {map[string]int{outer: 403, port: 403, bare: 403}, "", true},
		"not up yet":                {map[string]int{outer: 503}, "", false},
		"does not answer":           {nil, "", false},
		"went away in between":      {map[string]int{outer: 403}, "", false},
	} {
		host, sure := innerHost(outer, 8080, false, func(h string) int { return x.says[h] })
		if host != x.host || sure != x.sure {
			t.Errorf("%s: %q %v", name, host, sure)
		}
	}
	for code, want := range map[int]string{401: "", 403: "", 400: port, 421: port} {
		host, sure := innerHost(outer, 8080, true, func(h string) int { return map[string]int{outer: code, port: 200}[h] })
		if host != want || !sure {
			t.Errorf("%d where strangers come in: %q %v", code, host, sure)
		}
	}
}

func TestTheInnerHostIsReported(t *testing.T) {
	t.Parallel()
	free, fixed := once("free", &spec.Web{Service: "web", Port: 80}, spec.RestartUnasked), once("fixed", &spec.Web{Service: "web", Port: 80, Host: "a:1"}, spec.RestartUnasked)
	r, _ := watched(t, free, fixed)
	for app, want := range map[string]string{"free": "localhost:80", "fixed": ""} {
		if err := r.put(app, func(x *record) { x.Host = "localhost:80" }); err != nil {
			t.Fatal(err)
		}
		if s := r.stateOf(t, app); s.Host != want {
			t.Errorf("%s: %q", app, s.Host)
		}
	}
}

func TestTheAddressGoesIntoWhatHoldsIt(t *testing.T) {
	t.Parallel()
	whole, host := spec.Text{{Address: spec.AddressWhole}, {Text: "/"}}, spec.Text{{Address: spec.AddressHost}}
	p := once("one", nil, spec.RestartUnasked)
	x := &p.Services[0]
	x.Env = []spec.Var{{Name: "URL", Value: whole}, {Name: "PLAIN", Value: spec.Plain("a")}}
	x.Command, x.Health = []spec.Text{host}, &spec.Health{Test: []spec.Text{spec.Plain("CMD"), whole}}
	p.Configs = []spec.Config{{Name: "c", Content: host}}
	x.Mounts = []spec.Mount{{Kind: spec.FromConfig, Name: "c", Target: "/c"}}
	s := run.Slot{Plan: p, Placement: 1, Address: "http://192.0.2.1:8101"}
	r := offline(t, t.TempDir())
	kept := []string{}
	c := r.service(r.main(), s, "m", *x, imageConfig{}, func(v string) string { kept = append(kept, v); return numbered("n", len(kept)) })
	if strings.Join(kept, " ") != "http://192.0.2.1:8101/ 192.0.2.1" || c.Entrypoint[0] != "192.0.2.1" || c.Health.Test[1] != "http://192.0.2.1:8101/" || len(c.Env) != 1 {
		t.Errorf("%q %+v", kept, c)
	}
	n := 0
	again := r.service(r.main(), run.Slot{Plan: p}, "m", *x, imageConfig{}, func(string) string { n++; return numbered("n", n) })
	if again.SecretEnv["URL"] != c.SecretEnv["URL"] || again.Secrets[0] != c.Secrets[0] {
		t.Error("a database that is loaded alone would get other values")
	}
	was := mark("salt", "h", s)
	if s.Address = "http://192.0.2.1:8102"; mark("salt", "h", s) == was {
		t.Error("another address changes nothing")
	}
	s.Plan = once("one", nil, spec.RestartUnasked)
	was = mark("salt", "h", s)
	if s.Address = ""; mark("salt", "h", s) != was {
		t.Error("an address nobody holds makes other containers")
	}
}

func TestARegistryThatRefusesIsToldFromAWayThatIsCut(t *testing.T) {
	t.Parallel()
	r := offline(t, t.TempDir())
	for status, want := range map[int]error{http.StatusNotFound: run.ErrRegistry, http.StatusTooManyRequests: run.ErrRegistryLimit, http.StatusInternalServerError: devices.ErrDownload} {
		if err := r.undelivered(spec.Image{}, &engine.DownloadError{Status: status}); !errors.Is(err, want) {
			t.Errorf("%d: %v", status, err)
		}
	}
	for said, want := range map[string]error{
		"toomanyrequests: You have reached your unauthenticated pull rate limit": run.ErrRegistryLimit,
		"manifest unknown":                                         run.ErrRegistry,
		"requested access to the resource is denied":               run.ErrRegistry,
		"lstat merged/home: permission denied":                     devices.ErrDownload,
		"received unexpected HTTP status: 503 Service Unavailable": run.ErrRegistry,
		"dial tcp: lookup registry.example: no such host":          devices.ErrDownload,
		"": devices.ErrDownload,
	} {
		if err := r.undelivered(spec.Image{}, &engine.DownloadError{Said: said}); !errors.Is(err, want) {
			t.Errorf("%q: %v", said, err)
		}
	}
}

func TestGivenValuesAndTheSoftLimit(t *testing.T) {
	t.Parallel()
	p := once("one", nil, spec.RestartUnasked)
	x := &p.Services[0]
	x.Env = []spec.Var{{Name: "KEY", Value: spec.Text{{Given: "PopcanS3Secret"}}}}
	x.Limits.Soft = 300 << 20
	s := run.Slot{Plan: p, Placement: 1, Given: map[string]string{"PopcanS3Secret": "s3cret"}}
	kept := []string{}
	c := offline(t, t.TempDir()).service(ground{}, s, "m", *x, imageConfig{}, func(v string) string { kept = append(kept, v); return "name" })
	if strings.Join(kept, " ") != "s3cret" || c.SecretEnv["KEY"] == "" || c.Limits.Unified["memory.high"] != "314572800" {
		t.Errorf("%q %+v", kept, c)
	}
	was := mark("salt", "h", s)
	if s.Given = map[string]string{"PopcanS3Secret": "other", "PopcanS3Browser": "unused"}; mark("salt", "h", s) == was {
		t.Error("another secret changes nothing")
	}
}

func TestACopyBetweenMachinesIsSlowedDownBeforeItsMemoryEnds(t *testing.T) {
	t.Parallel()
	for _, side := range []run.Side{run.Give, run.Take} {
		if l := carryBox("popcan-carry-one", "image", "one", run.Carry{Side: side}).Limits; l.Memory.Limit != 512<<20 || l.Unified["memory.high"] != "357913941" {
			t.Errorf("%s: %+v", side, l)
		}
	}
}
