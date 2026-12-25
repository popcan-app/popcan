package calls

import (
	"testing"

	"github.com/popcan-app/popcan/internal/voice/voicetest"
)

func TestATaskGetsNoNumberOfAnExtension(t *testing.T) {
	t.Parallel()
	e := setup(t)
	office := e.trunk(t, SipTrunkInput{Name: "Office", Host: "pbx.example.com", Username: "1001", Password: "pw"})
	mobile := e.trunk(t, SipTrunkInput{Name: "Mobile", Host: "sip.example.com", Username: "alex", Password: "pw", Number: "+15550100"})
	for line, want := range map[string]string{office.Line: "", mobile.Line: "+15550100"} {
		w, number, err := e.svc.WaitForTask(t.Context(), WaitInput{Line: line, Mode: "voice"}, ForTask{Work: "w_" + line})
		if err != nil || w.Line != line || number != want {
			t.Errorf("%q %v, want %q", number, err, want)
		}
	}
}

func TestE2EACodeWithAHashIsDialled(t *testing.T) {
	t.Parallel()
	e := newExtensionE2E(t)
	id := e.svc.hand(t).dial(t, e.trunk.Line, "*21#")
	in, err := e.prov.NextDial(within(t))
	if err != nil {
		t.Fatal(err)
	}
	if in.To() != "*21%23" {
		t.Fatalf("dialled %q", in.To())
	}
	if err := in.Reject(within(t), voicetest.CodeBusy); err != nil {
		t.Fatal(err)
	}
	e.row(t, id, "busy")
}
