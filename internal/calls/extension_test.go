package calls

import (
	"testing"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
	"github.com/popcan-app/popcan/internal/voice/voicetest"
)

func TestAnExtensionDialsWhatWasTyped(t *testing.T) {
	t.Parallel()
	const own, provider = "1001@pbx.example.com", "+14155550123"
	for _, c := range []struct {
		typed, to string
		code      wire.ErrorCode
		reason    wire.ConfirmReason
	}{
		{"7", "7", "", ""},
		{"1002", "1002", "", ""},
		{"*97", "*97", "", ""},
		{"1001", "1001", "", ""},
		{"1101", "1101", "", ""},
		{"8002", "8002", "", ""},
		{"802", "802", "", ""},
		{"900", "900", "", ""},
		{"70", "70", "", ""},
		{"200 1234", "2001234", "", ""},
		{"030 123456", "030123456", "", ""},
		{"+1 415 555 0123", "+14155550123", "", ""},
		{"+1 900 555 0100", "+19005550100", wire.CodeConfirm, wire.ConfirmPremium},
		{"0049 900 1234567", "00499001234567", wire.CodeConfirm, wire.ConfirmPremium},
		{"011 49 900 1234567", "011499001234567", wire.CodeConfirm, wire.ConfirmPremium},
		{"1 900 555 0100", "19005550100", wire.CodeConfirm, wire.ConfirmPremium},
		{"881 1234", "8811234", "", ""},
		{"3490 5123", "34905123", "", ""},
		{"+8816 1234 5678", "+881612345678", wire.CodeConfirm, wire.ConfirmSatellite},
		{"002", "", wire.CodeEmergency, ""},
		{"+7 02", "", wire.CodeEmergency, ""},
		{"9 000", "", wire.CodeEmergency, ""},
		{"02", "", wire.CodeEmergency, ""},
		{"110", "", wire.CodeEmergency, ""},
		{"0110", "", wire.CodeEmergency, ""},
		{"9 101", "", wire.CodeEmergency, ""},
		{"90112", "", wire.CodeEmergency, ""},
		{"1911", "", wire.CodeEmergency, ""},
		{"#31#0112", "", wire.CodeEmergency, ""},
		{"112", "", wire.CodeEmergency, ""},
		{"9 911", "", wire.CodeEmergency, ""},
		{"*31#112", "", wire.CodeEmergency, ""},
		{"+49 112", "", wire.CodeEmergency, ""},
		{"0044 999", "", wire.CodeEmergency, ""},
		{"*21#", "*21#", "", ""},
		{"#31#1002", "#31#1002", "", ""},
		{"*21*1002#", "*21*1002#", "", ""},
		{"*21*00499001234567#", "*21*00499001234567#", wire.CodeConfirm, wire.ConfirmPremium},
		{"*21*112#", "", wire.CodeEmergency, ""},
		{"#", "", wire.CodeInvalid, ""},
		{"alice", "", wire.CodeInvalid, ""},
		{"12345678901234567890", "", wire.CodeInvalid, ""},
	} {
		if got := checkNumber(c.typed, own); got.to != c.to || got.code != c.code || got.reason != c.reason {
			t.Errorf("%q: %+v, want %+v", c.typed, got, c)
		}
	}
	if got := checkNumber("62266", provider); got.reason != wire.ConfirmShort {
		t.Errorf("a short number at a provider is not asked about: %+v", got)
	}
}

func TestCallersOnAnExtension(t *testing.T) {
	t.Parallel()
	const own, provider = "1001@pbx.example.com", "+15550101"
	for _, c := range []struct {
		party      voice.Party
		line, want string
	}{
		{voice.Party{Number: "7"}, own, "7"},
		{voice.Party{Number: "front_door"}, own, "front_door"},
		{voice.Party{Number: "2001234"}, own, "2001234"},
		{voice.Party{Number: "7", Anonymous: true}, own, ""},
		{voice.Party{Number: "7"}, provider, ""},
		{voice.Party{Number: "alice"}, provider, ""},
		{voice.Party{Number: "15550142"}, provider, "+15550142"},
	} {
		if got := peerOf(c.party, c.line); got != c.want {
			t.Errorf("%+v on %s: %q, want %q", c.party, c.line, got, c.want)
		}
	}
	for _, c := range []struct {
		a, b string
		same bool
	}{{"+4930123456", "4930123456", true}, {"7", "7", true}, {"7", "8", false}, {"", "7", false}, {"1002", "1003", false}} {
		if samePeer(c.a, c.b) != c.same {
			t.Errorf("%q and %q", c.a, c.b)
		}
	}
	names := map[string]string{"+4930123456": "Mira"}
	if n, ok := nameOf(names, "4930123456"); !ok || n != "Mira" {
		t.Error("a contact is not found by a number without +")
	}
	if n, ok := nameOf(names, "7"); ok || n != "" {
		t.Error("a short number got a name")
	}
}

func TestBlockedExtension(t *testing.T) {
	t.Parallel()
	e := setup(t)
	tr := e.trunk(t, SipTrunkInput{Name: "Office", Host: "pbx.example.com", Username: "1001", Password: "pw"})
	ctx := t.Context()
	go e.svc.serve(ctx)
	if _, err := e.st.DB.ExecContext(ctx, `INSERT INTO tel_blocked (number, created_at) VALUES ('7', 1), (?, 1)`, telephony.Normalize("front_door")); err != nil {
		t.Fatal(err)
	}
	for _, from := range []string{"7", "front_door"} {
		o := newOffer(tr.ID, voice.Party{Number: from}, "1001")
		e.phone.in <- o
		waitFor(t, "the refusal", func() bool { return o.rejection() == voice.RejectDecline })
		if c := e.waitStatus(t, "blocked"); c.Peer != from || c.BlockedReason != "blocked" {
			t.Fatalf("%s: %+v", from, c)
		}
		if _, err := e.st.DB.ExecContext(ctx, `DELETE FROM tel_calls`); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAWaitOnAnExtensionKnowsANumberWrittenWithZeros(t *testing.T) {
	t.Parallel()
	e := setup(t)
	tr := e.trunk(t, SipTrunkInput{Name: "Office", Host: "pbx.example.com", Username: "1001", Password: "pw"})
	w, err := e.svc.OpenWait(t.Context(), WaitInput{Line: tr.Line, Mode: "number", From: "0049 30 123456"}, ForTask{})
	if err != nil {
		t.Fatal(err)
	}
	for _, peer := range []string{"+4930123456", "4930123456"} {
		if got, ok := e.svc.waitOf(tr.Line, peer, false); !ok || got.ID != w.ID {
			t.Errorf("%s does not belong to the wait", peer)
		}
	}
}

func TestAMissedNameIsNoCode(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]bool{"4021": true, "": false, "alice": false, "40-21": false} {
		if isDigits(in) != want {
			t.Errorf("%q", in)
		}
	}
}

func TestEncryptionBelongsToOneConnection(t *testing.T) {
	t.Parallel()
	e := setup(t)
	ctx := t.Context()
	open := e.trunk(t, SipTrunkInput{Name: "Open", Host: "one.example.com", Username: "alex", Password: "pw"})
	closed := e.trunk(t, SipTrunkInput{Name: "Closed", Host: "two.example.com", Port: 5071, Username: "alex", Password: "pw", Transport: "tls", SRTP: true})
	if !closed.SRTP || open.SRTP {
		t.Fatalf("%+v %+v", open, closed)
	}
	for _, a := range e.phone.config().Trunks {
		if want := a.ID == closed.ID; a.Secure != want || (a.Transport == voice.TLS) != want || want && a.Port != 5071 {
			t.Errorf("%+v", a)
		}
	}
	for _, transport := range []string{"", "udp", "tcp"} {
		if _, err := e.svc.CreateTrunk(ctx, SipTrunkInput{Name: "Bad", Host: "three.example.com", Username: "alex", Password: "pw", Transport: transport, SRTP: true}); err == nil {
			t.Errorf("sound keys would travel over %q in the clear", transport)
		}
	}
	if tr, err := e.svc.UpdateTrunk(ctx, closed.ID, SipTrunkInput{Name: "Closed", Host: "two.example.com", Username: "bob", Transport: "tls"}); err != nil || tr.SRTP {
		t.Fatalf("%+v %v", tr, err)
	}
	if line, err := e.st.Q.TelLineGet(ctx, closed.Line); err != nil || line.Number != "bob@two.example.com" {
		t.Fatalf("%q %v", line.Number, err)
	}
}

func newExtensionE2E(t *testing.T) *e2e {
	t.Helper()
	e := newE2E(t, false)
	ctx := within(t)
	if err := e.svc.DeleteTrunk(ctx, e.trunk.ID); err != nil {
		t.Fatal(err)
	}
	eventuallyE2E(t, "the sign-out", func() bool { return e.prov.Bindings() == 0 })
	var err error
	if e.trunk, err = e.svc.CreateTrunk(ctx, SipTrunkInput{Name: "Office", Host: "127.0.0.1", Port: e.prov.UDPPort(), Domain: siptest.Domain, Username: siptest.User, Password: siptest.Password}); err != nil {
		t.Fatal(err)
	}
	eventuallyE2E(t, "registration", func() bool { return e.prov.Bindings() == 1 })
	return e
}

func TestE2EExtensionCallsOut(t *testing.T) {
	t.Parallel()
	e := newExtensionE2E(t)
	id := e.svc.hand(t).dial(t, e.trunk.Line, "*97")
	in, err := e.prov.NextDial(within(t))
	if err != nil {
		t.Fatal(err)
	}
	if in.To() != "*97" || in.From() != siptest.User {
		t.Fatalf("dialled %q as %q", in.To(), in.From())
	}
	if err := in.Reject(within(t), voicetest.CodeBusy); err != nil {
		t.Fatal(err)
	}
	e.row(t, id, "busy")
}

func TestE2EShortAndNamedCallersRing(t *testing.T) {
	t.Parallel()
	e := newExtensionE2E(t)
	e.set.set(KeyBlockSpam, "true")
	for _, from := range []string{"7", "front_door"} {
		out := e.call(t, voicetest.Call{From: from, To: siptest.User})
		id := e.ringing(t)
		if c := e.svc.find(id); c == nil || c.peer != from {
			t.Fatalf("%q does not ring as itself", from)
		}
		if err := out.Cancel(within(t)); err != nil {
			t.Fatal(err)
		}
		e.row(t, id, "missed")
	}
}
