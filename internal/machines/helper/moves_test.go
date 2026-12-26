package helper

import (
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func TestAPhoneOnTrialAndACopyThatIsNotBuilt(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	h := p.start(t)
	create(t, p)
	done(t, h, order(t, wire.PhoneStart, phone(wire.Phone{Trial: time.Minute})))
	if !p.phone.OnTrial("phone") || state(p) != devices.Running {
		t.Fatal("not on trial")
	}
	done(t, h, order(t, wire.PhoneConfirm, phone(wire.Phone{})))
	if err := p.phone.EndTrial(t.Context(), "phone"); err != nil || state(p) != devices.Running {
		t.Fatal("a phone that was confirmed stopped", err)
	}
	side := wire.Carry{Job: "sjob_aaaaaaaaaaaaaaaa", Side: devices.Give, Deep: []string{}}
	for _, k := range []wire.Kind{wire.PhoneCarry, wire.PhoneCarryEnd} {
		if r := ended(t, h, order(t, k, phone(wire.Phone{Carry: &side}))); r.Answer.Refusal == nil || r.Answer.Refusal.Code != "unsupported" {
			t.Errorf("%s: %+v", k, r.Answer)
		}
	}
}
