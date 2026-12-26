package wire

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/serverapps/run"
)

func TestTheOrdersOfAMoveOfThePhone(t *testing.T) {
	t.Parallel()
	side := Carry{Job: "sjob_aaaaaaaaaaaaaaaa", Side: devices.Take}
	for name, x := range map[string]struct {
		kind Kind
		body Phone
		ok   bool
	}{
		"a side":                  {PhoneCarry, Phone{ID: "phone", Carry: &side}, true},
		"its end":                 {PhoneCarryEnd, Phone{ID: "phone", Carry: &side}, true},
		"a confirmation":          {PhoneConfirm, Phone{ID: "phone"}, true},
		"a start on trial":        {PhoneStart, Phone{ID: "phone", Trial: 10 * time.Minute}, true},
		"no side":                 {PhoneCarry, Phone{ID: "phone"}, false},
		"a stop with a side":      {PhoneStop, Phone{ID: "phone", Carry: &side}, false},
		"a stop on trial":         {PhoneStop, Phone{ID: "phone", Trial: time.Minute}, false},
		"a trial without an end":  {PhoneStart, Phone{ID: "phone", Trial: run.MaxTrial + 1}, false},
		"a trial that goes back":  {PhoneStart, Phone{ID: "phone", Trial: -1}, false},
		"the second folder":       {PhoneCarryEnd, Phone{ID: "phone", Carry: &Carry{Job: side.Job, Side: devices.Take, Part: 1, Deep: []string{"."}, Drop: []string{"Media/films"}}}, true},
		"a folder too many":       {PhoneCarry, Phone{ID: "phone", Carry: &Carry{Job: side.Job, Side: devices.Take, Part: maxDeep}}, false},
		"all shared ones to drop": {PhoneCarryEnd, Phone{ID: "phone", Carry: &Carry{Job: side.Job, Side: devices.Take, Drop: []string{"."}}}, false},
		"one outside to drop":     {PhoneCarryEnd, Phone{ID: "phone", Carry: &Carry{Job: side.Job, Side: devices.Take, Drop: []string{"../notes"}}}, false},
		"a job that is a path":    {PhoneCarry, Phone{ID: "phone", Carry: &Carry{Job: "../x", Side: devices.Give}}, false},
		"a confirmation of a job": {PhoneConfirm, Phone{ID: "phone", Carry: &side}, false},
	} {
		if err := order(x.kind, 2, x.body).Check(); (err == nil) != x.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestWhatAMachineHolds(t *testing.T) {
	t.Parallel()
	f := Facts{Protocol: Protocol, Held: &Held{
		Phones: []HeldPhone{{ID: "phone", Data: "d1", Placement: 2, State: devices.Running, Trial: true}},
		Apps:   []HeldApp{{App: "notes", Placement: 3, State: run.Healthy}},
	}}
	b, err := json.Marshal(f)
	var got Facts
	if err != nil || Decode(bytes.NewReader(b), MaxMessage, &got) != nil || got.Held == nil || got.Held.Apps[0].Placement != 3 {
		t.Fatalf("%v %+v", err, got.Held)
	}
	for name, h := range map[string]Held{
		"two of one name":     {Apps: []HeldApp{{App: "notes"}, {App: "notes"}}},
		"a path as an app":    {Apps: []HeldApp{{App: "../notes"}}},
		"a lower number":      {Phones: []HeldPhone{{ID: "phone", Placement: -1}}},
		"a plan that is none": {Apps: []HeldApp{{App: "notes", Plan: "x"}}},
		"too many":            {Phones: make([]HeldPhone, maxHeld+1)},
	} {
		if (Facts{Protocol: Protocol, Held: &h}).Check() == nil {
			t.Error(name)
		}
	}
	full := Held{}
	for i := range maxHeld {
		n := string(rune('a'+i/26)) + string(rune('a'+i%26))
		full.Apps = append(full.Apps, HeldApp{App: "a-name-of-some-length-" + n, Placement: 1 << 40, Plan: string(bytes.Repeat([]byte("a"), 64)), State: run.Starting, Trial: true})
	}
	if b, err := json.Marshal(full); err != nil || len(b) > MaxMessage/2 {
		t.Errorf("a full list takes %d of %d bytes, %v", len(b), MaxMessage, err)
	}
}
