package helper

import (
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func TestAPhoneOnTrialAndAnEngineThatCannotCopy(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	p.o.Phone = p.phone.phoneEngine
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
	for _, k := range []wire.Kind{wire.PhoneCarry, wire.PhoneCarryEnd} {
		if r := ended(t, h, order(t, k, phone(wire.Phone{Carry: &aSide}))); r.Answer.Refusal == nil || r.Answer.Refusal.Code != "unsupported" {
			t.Errorf("%s: %+v", k, r.Answer)
		}
	}
}

func TestAMachineNamesThePhoneThatLiesHere(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	h := p.start(t)
	if x := h.held(t.Context()); x == nil || len(x.Phones) != 0 || len(x.Apps) != 0 {
		t.Fatalf("an empty machine: %+v", x)
	}
	own := spec
	own.DataID = "d1"
	done(t, h, order(t, wire.PhoneCreate, wire.Phone{Spec: &own}))
	done(t, h, order(t, wire.PhoneStart, phone(wire.Phone{Trial: time.Minute})))
	want := wire.HeldPhone{ID: "phone", Data: "d1", Placement: 3, State: devices.Running, Trial: true}
	x := h.held(t.Context())
	if x == nil || len(x.Phones) != 1 || x.Phones[0] != want {
		t.Fatalf("%+v", x)
	}
	if f := (wire.Facts{Protocol: wire.Protocol, Held: x}); f.Check() != nil {
		t.Fatal(f.Check())
	}
	h.o.AppsLost = errors.New("the list is broken")
	if x := h.held(t.Context()); x != nil {
		t.Fatalf("apps that are not known: %+v", x)
	}
}
