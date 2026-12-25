package docker

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

func TestADownloadCountsItsLayers(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		lines string
		want  []devices.Fetched
		err   error
	}{
		"layers": {lines: `{"status":"Pulling from popcan-app/device","id":"16"}
{"status":"Pulling fs layer","progressDetail":{},"id":"a"}
{"status":"Already exists","id":"z"}
{"status":"Downloading","progressDetail":{"current":10,"total":100},"id":"a"}
{"status":"Downloading","progressDetail":{"current":5,"total":50},"id":"b"}
{"status":"Download complete","progressDetail":{},"id":"a"}
{"status":"Extracting","progressDetail":{"current":1,"total":100},"id":"a"}
{"status":"Pull complete","id":"b"}
`, want: []devices.Fetched{{Bytes: 10, Total: 100}, {Bytes: 15, Total: 150}, {Bytes: 105, Total: 150}, {Bytes: 150, Total: 150, Unpacking: true}}},
		"Podman is silent while it unpacks": {lines: `{"status":"Pulling fs layer","progressDetail":{},"id":"a"}
{"status":"Pulling fs layer","progressDetail":{},"id":"b"}
{"status":"Downloading","progressDetail":{"current":300,"total":1000},"id":"a"}
{"status":"Downloading","progressDetail":{"current":30,"total":60},"id":"b"}
{"status":"Downloading","progressDetail":{"current":500,"total":1000},"id":"a"}
{"status":"Download complete","progressDetail":{},"id":"b"}
{"status":"Downloading","progressDetail":{"current":720,"total":1000},"id":"a"}
{"status":"Downloading","progressDetail":{"current":950,"total":1000},"id":"a"}
{"status":"Download complete","progressDetail":{},"id":"a"}
`, want: []devices.Fetched{
			{Bytes: 300, Total: 1000},
			{Bytes: 330, Total: 1060},
			{Bytes: 530, Total: 1060},
			{Bytes: 560, Total: 1060},
			{Bytes: 780, Total: 1060, Unpacking: true},
			{Bytes: 1010, Total: 1060, Unpacking: true},
			{Bytes: 1060, Total: 1060, Unpacking: true},
		}},
		"begun again": {lines: `{"status":"Downloading","progressDetail":{"current":10,"total":100},"id":"a"}
{"status":"Download complete","progressDetail":{},"id":"a"}
{"status":"Pulling fs layer","progressDetail":{},"id":"a"}
{"status":"Downloading","progressDetail":{"current":10,"total":100},"id":"a"}
`, want: []devices.Fetched{{Bytes: 10, Total: 100}, {Bytes: 100, Total: 100, Unpacking: true}, {Total: 100}, {Bytes: 10, Total: 100}}},
		"broken off":  {lines: `{"error":"connection reset"}`, err: devices.ErrDownload},
		"a full disk": {lines: `{"error":"write /var/lib: no space left on device"}`, err: devices.ErrDiskFull},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/images/create") {
					_, _ = io.WriteString(w, tc.lines)
					return
				}
				if strings.HasSuffix(r.URL.Path, "/version") {
					_, _ = io.WriteString(w, `{"ApiVersion":"1.47"}`)
					return
				}
				w.WriteHeader(http.StatusNotFound)
			}))
			defer hs.Close()
			p := provider(hs.URL, nil)
			if has, err := p.HasImage(t.Context()); has || err != nil {
				t.Fatal(has, err)
			}
			var got []devices.Fetched
			err := p.FetchImage(t.Context(), func(f devices.Fetched) { got = append(got, f) })
			if !errors.Is(err, tc.err) || !slices.Equal(got, tc.want) {
				t.Fatalf("%+v %v", got, err)
			}
			if tc.err != nil && !errors.Is(err, devices.ErrUnavailable) {
				t.Fatal(err)
			}
		})
	}
}

func TestNothingIsDownloadedWhereNoPhoneCanRun(t *testing.T) {
	t.Parallel()
	f, hs := startFake(t)
	p := provider(hs.URL, func(c *Config) { c.ProcDevices = "testdata/missing" })
	if err := p.FetchImage(t.Context(), nil); !errors.Is(err, devices.ErrHost) {
		t.Fatal(err)
	}
	if slices.Contains(f.requests, "POST /images/create") {
		t.Fatal("downloaded")
	}
}

func TestTwoWhoAskForOneImageDownloadItOneAfterTheOther(t *testing.T) {
	t.Parallel()
	began, end := make(chan struct{}, 2), make(chan struct{})
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/images/create") {
			began <- struct{}{}
			<-end
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	defer hs.Close()
	p := provider(hs.URL, nil)
	done := make(chan error, 1)
	go func() { done <- p.FetchImage(t.Context(), nil) }()
	<-began
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := p.FetchImage(ctx, nil); !errors.Is(err, context.DeadlineExceeded) || len(began) != 0 {
		t.Errorf("a second download began beside the first: %v", err)
	}
	close(end)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := p.FetchImage(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
}
