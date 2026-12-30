//go:build it && linux

package podman

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestITServerAppsTakeAFile(t *testing.T) {
	b := itRuntime(t)
	script := `echo ready
until [ -e "/in/Bill 1.pdf" ]; do ls -A /in | grep -v "^[.]popcan" | grep -vxF "Bill 1.pdf" && echo early; done
stat -c "%u %g %a" "/in/Bill 1.pdf"; wc -c <"/in/Bill 1.pdf"; ls -A /in | wc -l
cat "/in/Bill 1.pdf" >/dev/null && rm "/in/Bill 1.pdf"; echo end; sleep 1000`
	s := b.shell("one", "chown 33:33 /in; "+as33(script), func(p *spec.Plan) {
		p.Folders = append(p.Folders, spec.Folder{Kind: spec.Own, Name: "in", From: "web"})
		p.Services[0].Mounts = append(p.Services[0].Mounts, spec.Mount{Kind: spec.FromOwn, Name: "in", Target: "/in"})
		p.Takes = "in"
	})
	if err := b.start(t, s); err != nil {
		t.Fatal(err)
	}
	b.saying(t, "one", "ready\n")
	size := int64(20 << 20)
	name, err := b.Hand(t.Context(), "one", 1, "Bill 1.pdf", size, strings.NewReader(strings.Repeat("x", int(size))))
	if err != nil || name != "Bill 1.pdf" {
		t.Fatalf("%q %v", name, err)
	}
	if taken, err := b.Handed(t.Context(), "one", 1, name, 30*time.Second); err != nil || !taken {
		t.Errorf("taken %v %v", taken, err)
	}
	if got := b.saying(t, "one", "end\n"); got != "ready\n33 33 664\n20971520\n1\nend\n" {
		t.Errorf("%q", got)
	}
	if name, err = b.Hand(t.Context(), "one", 1, "left.txt", 1, strings.NewReader("x")); err != nil {
		t.Fatal(err)
	}
	if taken, err := b.Handed(t.Context(), "one", 1, name, time.Second); err != nil || taken {
		t.Errorf("nobody took it: %v %v", taken, err)
	}
	if err := b.start(t, b.shell("two", "sleep 1000", nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Hand(t.Context(), "two", 1, "a", 1, strings.NewReader("x")); !errors.Is(err, run.ErrInvalid) {
		t.Errorf("an app that takes nothing: %v", err)
	}
}
