package docker

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/phonefit"
)

func TestTheDataOfAPhoneIsFittedInAContainerWithNothingElse(t *testing.T) {
	t.Parallel()
	said := slices.Concat(frame(2, "a warning"), frame(1, `{"was":"amd64","changed":true,`), frame(1, `"apps":[{"package":"org.example.game","code":3,"signers":[],"abis":["x86_64"],"fate":"off"}]}`+"\n"))
	f, _ := startFake(t)
	var made []byte
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/attach") {
			_, _ = w.Write(said)
			return
		}
		if r.URL.Query().Get("name") == helperName("dfit") {
			made = body(t, r)
		}
		f.ServeHTTP(w, r)
	}))
	t.Cleanup(hs.Close)
	p := provider(hs.URL, nil)
	job := phonefit.Job{Arch: "arm64"}
	if _, err := p.FitData(t.Context(), "dfit", job); !errors.Is(err, devices.ErrNotFound) {
		t.Fatal("without a phone:", err)
	}
	if _, err := p.Create(t.Context(), devices.Spec{ID: "dfit", Name: "x", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	r, err := p.FitData(t.Context(), "dfit", job)
	if err != nil || !r.Changed || len(r.Apps) != 1 || r.Apps[0].Fate != phonefit.Off {
		t.Fatalf("%+v %v", r, err)
	}
	for _, want := range []string{`"sidecar","fit"`, `"NetworkMode":"none"`, `"ReadonlyRootfs":true`, dataVolume("dfit")} {
		if !strings.Contains(string(made), want) {
			t.Errorf("no %s in %s", want, made)
		}
	}
	if err := p.Start(t.Context(), "dfit"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.FitData(t.Context(), "dfit", job); !errors.Is(err, devices.ErrState) {
		t.Fatal("the data of a phone that runs:", err)
	}
	job.Look = true
	if _, err := p.FitData(t.Context(), "dfit", job); err != nil {
		t.Fatal("a look at a phone that runs:", err)
	}
	said = frame(1, `{"was":"","changed":false,"apps":[],"error":"swap"}`)
	if _, err := p.FitData(t.Context(), "dfit", job); !errors.Is(err, phonefit.ErrSwap) {
		t.Fatal(err)
	}
}

func body(t *testing.T, r *http.Request) []byte {
	t.Helper()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	r.Body = io.NopCloser(bytes.NewReader(b))
	return b
}
