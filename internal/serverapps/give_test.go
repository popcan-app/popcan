package serverapps_test

import (
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
)

const taking = `name: notes
services:
  web:
    image: example.org/notes:1
    volumes: ["./inbox:/in"]
    deploy: {resources: {limits: {memory: 256M}}}
x-popcan:
  version: 1
  takes: inbox
  web: {service: web, port: 80}
`

func TestAnAppGetsANewFile(t *testing.T) {
	t.Parallel()
	r := started(t)
	give := func(name, body string, size int64, wait time.Duration) (serverapps.ServerAppGiven, error) {
		return r.m.Give(t.Context(), app, name, size, strings.NewReader(body), wait)
	}
	_, err := give("a.pdf", "x", 1, 0)
	want(t, err, serverapps.ErrNotFound)
	r.installed(version("1"))
	_, err = give("a.pdf", "x", 1, 0)
	want(t, err, serverapps.ErrTakesNone)
	if l, err := r.m.Takers(t.Context()); err != nil || len(l) != 0 {
		t.Fatal(l, err)
	}
	r.installed(taking)
	if l, err := r.m.Takers(t.Context()); err != nil || len(l) != 1 || l[0].App != app {
		t.Fatal(l, err)
	}
	for i, name := range []string{"a.pdf", "../../.a.pdf"} {
		got, err := give(name, "data", 4, 0)
		if err != nil || got.Taken || strings.ContainsAny(got.Name, "/") || strings.HasPrefix(got.Name, ".") {
			t.Fatalf("%+v %v", got, err)
		}
		if n := len(r.box.Handing(app)); n != i+1 {
			t.Fatalf("%d files", n)
		}
	}
	for _, size := range []int64{3, 5} {
		if _, err := give("half.pdf", "data", size, 0); err == nil {
			t.Errorf("4 bytes went as %d", size)
		}
	}
	if len(r.box.Handing(app)) != 2 {
		t.Error("half a file is there")
	}
	r.box.Takes(app, true)
	if got, err := give("b.pdf", "data", 4, time.Second); err != nil || !got.Taken {
		t.Fatalf("%+v %v", got, err)
	}
}
