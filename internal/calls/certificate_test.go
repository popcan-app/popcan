package calls

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/voice"
)

func TestTheOwnerAcceptsTheCertificateShown(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	in := SipTrunkInput{Name: "Office", Host: "pbx.example.com", Username: "1001", Password: "pw", Transport: "tls", SRTP: true}
	tr := e.trunk(t, in)
	shown, other := strings.Repeat("ab", 32), strings.Repeat("cd", 32)
	path := "/api/v1/calls/trunks/" + tr.ID + "/certificate"
	accept := func(fp string) int {
		code, _ := e.a.Do(http.MethodPost, path, `{"fingerprint":"`+fp+`"}`)
		return code
	}
	if got := accept(shown); got != http.StatusUnprocessableEntity {
		t.Fatalf("a certificate no server showed: %d", got)
	}
	e.phone.refuse(shown)
	if got := accept(other); got != http.StatusUnprocessableEntity {
		t.Fatalf("another certificate than the one shown: %d", got)
	}
	e.stale = errors.New("sign in again")
	if got := accept(shown); got < 400 {
		t.Fatalf("without a recent sign-in: %d", got)
	}
	e.stale = nil
	if got := accept(shown); got != http.StatusOK {
		t.Fatalf("%d", got)
	}
	pinned := func() string { return e.phone.config().Trunks[0].Certificate }
	if pinned() != shown {
		t.Fatalf("%q", pinned())
	}
	in.Password, in.Username = "", "1002"
	if tr, err := e.svc.UpdateTrunk(t.Context(), tr.ID, in); err != nil || tr.Accepted != shown || pinned() != shown {
		t.Fatalf("another user name on the same server: %+v %v", tr, err)
	}
	in.Host = "other.example.com"
	if tr, err := e.svc.UpdateTrunk(t.Context(), tr.ID, in); err != nil || tr.Accepted != "" || pinned() != "" {
		t.Fatalf("another server: %+v %v", tr, err)
	}
}

func (p *fakePhone) refuse(certificate string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refused = &voice.Registration{State: voice.RegFailed, Error: voice.RegCertificate, Certificate: certificate}
}
