//go:build it

package ddns

import (
	"crypto/tls"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"
)

func TestITPebble(t *testing.T) {
	dir := os.Getenv("POPCAN_IT_ACME")
	if dir == "" {
		t.Skip("POPCAN_IT_ACME: the directory of a local pebble started with PEBBLE_VA_ALWAYS_VALID=1")
	}
	u, err := url.Parse(dir)
	if err != nil || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1") {
		t.Fatal("POPCAN_IT_ACME must be a loopback address")
	}
	w := newWorld(t)
	w.at = time.Now()
	w.local = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	w.cfg.ACME = dir
	name := w.ready()
	st := w.svc.Status(t.Context())
	if st.Mode != "ddns" || st.CertError != "" || !st.Listening {
		t.Fatalf("status: %+v", st)
	}
	if e, _ := w.edge.DNSName(name); len(e.TXT) != 0 || len(e.A) != 1 {
		t.Fatalf("edge: %+v", e)
	}
}
