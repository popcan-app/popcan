//go:build it

package openvpn

import (
	"bufio"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/exits/exitstest"
	"github.com/popcan-app/popcan/internal/routing"
)

func TestITRealOpenVPN(t *testing.T) {
	profile, binary := os.Getenv("POPCAN_IT_OVPN_PROFILE"), os.Getenv("POPCAN_IT_OVPN_BINARY")
	target, stop := os.Getenv("POPCAN_IT_OVPN_TARGET"), os.Getenv("POPCAN_IT_OVPN_STOP")
	if profile == "" || binary == "" || target == "" {
		t.Skip("POPCAN_IT_OVPN_PROFILE, _BINARY, _TARGET (and _USER, _PASS, _STOP): a local OpenVPN server, its client profile and an HTTP address behind it")
	}
	if os.Geteuid() == 0 {
		t.Fatal("run as an unprivileged user: the exit needs no root and no tun device")
	}
	text, err := os.ReadFile(profile)
	if err != nil {
		t.Fatal(err)
	}
	o, err := routing.ParseOpenVPN(string(text))
	if err != nil {
		t.Fatal(err)
	}
	p := New(Options{Binary: binary, Self: self(t), Dir: shortDir(t)})
	t.Cleanup(func() { _ = p.Close() })
	s := exits.Spec{ID: "it", Kind: exits.KindOpenVPN, OpenVPN: o, Login: exits.Login{Username: os.Getenv("POPCAN_IT_OVPN_USER"), Password: os.Getenv("POPCAN_IT_OVPN_PASS")}}
	if err := p.Apply(t.Context(), []exits.Spec{s}); err != nil {
		t.Fatal(err)
	}
	exitstest.WaitUp(t, p, "it", 60*time.Second)
	c, err := p.Dial(t.Context(), "it", "tcp", target)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	req, _ := http.NewRequest(http.MethodGet, "http://"+target+"/", nil)
	if err := req.Write(c); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(c), req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("http through the exit: %v %v", resp, err)
	}
	_ = resp.Body.Close()
	_ = c.Close()
	if d, err := p.Probe(t.Context(), "it"); err != nil || d <= 0 {
		t.Fatalf("probe %v %v", d, err)
	}
	h := p.Health()[0]
	t.Logf("up: rx=%d tx=%d latency=%s", h.RX, h.TX, h.Latency)

	if stop == "" {
		return
	}
	if out, err := exec.Command("sh", "-c", stop).CombinedOutput(); err != nil { //nolint:gosec // the test's own stop command
		t.Fatalf("stop the server: %v %s", err, out)
	}
	deadline := time.Now().Add(90 * time.Second)
	for p.Health()[0].State == exits.Up {
		if time.Now().After(deadline) {
			t.Fatal("still up after the server stopped")
		}
		time.Sleep(200 * time.Millisecond)
	}
	if _, err := p.Dial(t.Context(), "it", "tcp", target); !errors.Is(err, exits.ErrDown) {
		t.Fatalf("dial with the server gone: %v", err)
	}
	t.Logf("down: %+v", p.Health()[0])
}
