package docker

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
)

func framed(stream byte, s string) string {
	h := make([]byte, 8)
	h[0] = stream
	binary.BigEndian.PutUint32(h[4:], uint32(len(s)))
	return string(h) + s
}

func TestFaultTellsHowThePhoneEnded(t *testing.T) {
	t.Parallel()
	f, hs := startFake(t)
	p := provider(hs.URL, nil)
	if _, err := p.Fault(t.Context(), "dfault"); !errors.Is(err, devices.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := p.Create(t.Context(), devices.Spec{ID: "dfault", Name: "Fault", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	c := f.containers["popcan-dfault"]
	f.mu.Lock()
	c.Status, c.Exit, c.OOM, c.Error = "exited", 129, true, "no such device\n\u202e/dev/x"
	c.Log = framed(1, "init: starting\n") + framed(2, "init: \x1b[31mno binder\n\n"+strings.Repeat("x", 5000)+"\n")
	f.mu.Unlock()
	got, err := p.Fault(t.Context(), "dfault")
	if err != nil || got.Running || got.Exit != 129 || !got.Memory || got.Refused != "no such device /dev/x" {
		t.Fatalf("%+v %v", got, err)
	}
	if len(got.Lines) != 3 || got.Lines[0] != "init: starting" || got.Lines[1] != "init: [31mno binder" || len([]rune(got.Lines[2])) > maxFaultLine+1 {
		t.Fatalf("%q", got.Lines)
	}
}

func TestLastLines(t *testing.T) {
	t.Parallel()
	var many strings.Builder
	for i := range 50 {
		fmt.Fprintf(&many, "line %d\r\n", i)
	}
	if got := lastLines([]byte(many.String())); len(got) != devices.MaxFaultLines || got[len(got)-1] != "line 49" {
		t.Fatalf("%q", got)
	}
	if got := lastLines([]byte(framed(1, "a\n") + "\x01\x00\x00\x00\xff\xff\xff\xffcut")); !slices.Equal(got, []string{"a", "cut"}) {
		t.Fatalf("%q", got)
	}
}

func FuzzLastLines(f *testing.F) {
	f.Add([]byte(framed(1, "a\n") + framed(2, "b")))
	f.Add([]byte("plain\nlines"))
	f.Add([]byte("\x01\x00\x00\x00\xff\xff\xff\xff"))
	f.Fuzz(func(t *testing.T, b []byte) {
		got := lastLines(b)
		if len(got) > devices.MaxFaultLines || slices.ContainsFunc(got, func(l string) bool { return strings.ContainsAny(l, "\n\x1b\x00") }) {
			t.Fatalf("%q", got)
		}
	})
}
