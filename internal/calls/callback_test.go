package calls

import (
	"errors"
	"testing"
	"time"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
	"github.com/popcan-app/popcan/internal/voice/voicetest"
)

func TestE2EACallerByNameIsCalledBack(t *testing.T) {
	t.Parallel()
	e := newExtensionE2E(t)
	out := e.call(t, voicetest.Call{From: "front_door", To: siptest.User})
	id := e.ringing(t)
	if err := out.Cancel(within(t)); err != nil {
		t.Fatal(err)
	}
	e.row(t, id, "missed")
	b, err := e.svc.CallBack(t.Context(), id)
	if err != nil || b.Line != e.trunk.Line {
		t.Fatalf("%+v %v", b, err)
	}
	back := e.svc.hand(t).dial(t, b.Line, b.To)
	in, err := e.prov.NextDial(within(t))
	if err != nil {
		t.Fatal(err)
	}
	if in.To() != "front_door" {
		t.Fatalf("dialled %q", in.To())
	}
	if err := in.Reject(within(t), voicetest.CodeBusy); err != nil {
		t.Fatal(err)
	}
	if r := e.row(t, back, "busy"); r.Peer != "front_door" || r.LineID != e.trunk.Line {
		t.Fatalf("%+v", r)
	}
}

func TestWhoCanBeCalledBackByName(t *testing.T) {
	t.Parallel()
	e := setup(t)
	office := e.trunk(t, SipTrunkInput{Name: "Office", Host: "pbx.example.com", Username: "1001", Password: "pw"})
	door := e.trunk(t, SipTrunkInput{Name: "Door", Host: "door.example.com", Username: "1002", Password: "pw"})
	mobile := e.trunk(t, SipTrunkInput{Name: "Mobile", Host: "sip.example.com", Username: "alex", Password: "pw", Number: "+15550100"})
	call := func(line, peer string) string {
		id := ids.New("tc_")
		e.svc.logCall(t.Context(), id, line, peer, "in", "missed", "", "")
		return id
	}
	for _, peer := range []string{"", "1002", "112", "%31%31%32", "0900-1234567", "+x", "a%40b", "+4990012345"} {
		if _, err := e.svc.CallBack(t.Context(), call(office.Line, peer)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", peer, err)
		}
	}
	if _, err := e.svc.CallBack(t.Context(), call(mobile.Line, "alice")); !errors.Is(err, ErrInvalid) {
		t.Errorf("a name at a provider: %v", err)
	}
	b, err := e.svc.CallBack(t.Context(), call(office.Line, "alice"))
	if err != nil {
		t.Fatal(err)
	}
	refused := func(line string) {
		t.Helper()
		h := e.svc.hand(t)
		e.svc.handleDevice(t.Context(), h.k, wire.Dial{Req: 1, Key: ids.New("key_0123456789"), Line: line, To: b.To, SDP: offer})
		if m, ok := h.reply(t).(wire.Error); !ok || m.Code != wire.CodeInvalid {
			t.Fatalf("%+v", m)
		}
	}
	refused(door.Line)
	refused(mobile.Line)
	e.clock.Add(int64(callBackKeep / time.Second))
	refused(office.Line)
}
