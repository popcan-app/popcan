package slots

import (
	"errors"
	"testing"
	"time"
)

func TestTheOwnersWordOutweighsTouchesBeforeIt(t *testing.T) {
	at := func(s int) time.Time { return time.Unix(int64(1000+s), 0) }
	for _, c := range []struct {
		name    string
		asked   time.Time
		pinned  bool
		granted bool
	}{
		{"nobody asked", time.Time{}, false, false},
		{"asked before the touch", at(9), false, false},
		{"asked at the touch", at(10), false, false},
		{"asked after the touch", at(11), false, true},
		{"asked after the touch, pinned", at(11), true, false},
	} {
		core := NewCore(2)
		core.OwnerActivity(at(10))
		core.PinOwner(c.pinned)
		other, err := core.Submit(Request{Holder: Holder{Kind: KindMCP, ID: "other"}, Surface: "display:0"}, at(12))
		if err != nil || other.Lease != nil {
			t.Fatalf("%s: another work got the screen: %+v %v", c.name, other, err)
		}
		d, err := core.Submit(Request{Holder: Holder{Kind: KindAgent, ID: "chat"}, Surface: "display:0", Asked: c.asked}, at(12))
		if err != nil || (d.Lease != nil) != c.granted {
			t.Errorf("%s: %+v %v", c.name, d, err)
		}
	}
}

func TestTheWaitForTheOwnerIsAsLongAsSaid(t *testing.T) {
	at := func(s int) time.Time { return time.Unix(int64(1000+s), 0) }
	core := NewCore(2)
	core.OwnerActivity(at(20))
	d, err := core.Submit(Request{Holder: Holder{Kind: KindAgent, ID: "chat"}, Surface: "display:0"}, at(30))
	if err != nil || d.Lease != nil {
		t.Fatalf("%+v %v", d, err)
	}
	w, ok := core.Why(d.Waiter.ID, at(30))
	if !ok || !w.Owner || w.Pinned || !w.Own || !w.Until.Equal(at(140)) {
		t.Fatalf("%+v", w)
	}
	if len(core.Pump(at(139))) != 0 || len(core.Pump(at(140))) != 1 {
		t.Fatal("the screen is not free when the answer says")
	}
}

func TestGiveHandsTheScreenToOneHolder(t *testing.T) {
	now := time.Unix(1000, 0)
	for _, pinned := range []bool{false, true} {
		core := NewCore(2)
		core.OwnerActivity(now)
		core.PinOwner(pinned)
		for _, h := range []Holder{{Kind: KindMCP, ID: "other"}, {Kind: KindAgent, ID: "chat"}} {
			if d, err := core.Submit(Request{Holder: h, Surface: "display:0"}, now); err != nil || d.Lease != nil {
				t.Fatalf("%+v %v", d, err)
			}
		}
		if _, err := core.Give("nobody", now); !errors.Is(err, ErrUnknown) || core.ownerPinned != pinned {
			t.Fatalf("a hand-over to nobody: %v", err)
		}
		ds, err := core.Give("chat", now)
		if err != nil || len(ds) != 1 || ds[0].Lease.Holder.ID != "chat" {
			t.Fatalf("pinned %v: %+v %v", pinned, ds, err)
		}
		if next, err := core.Release(ds[0].Lease.ID, now.Add(time.Second)); err != nil || len(next) != 0 {
			t.Fatalf("the other work got the screen too: %+v %v", next, err)
		}
	}
}

func TestGiveResumesAPausedHolder(t *testing.T) {
	core := NewCore(2)
	now := time.Unix(1000, 0)
	d, err := core.Submit(Request{Holder: Holder{Kind: KindAgent, ID: "chat"}, Surface: "display:0"}, now)
	if err != nil || d.Lease == nil {
		t.Fatal(err)
	}
	core.PinOwner(true)
	_ = core.Pause(d.Lease.ID, true)
	if _, err := core.Give("chat", now); err != nil || core.ownerPinned || core.Check(d.Lease.ID, now) != nil {
		t.Fatalf("%v %v", err, core.Check(d.Lease.ID, now))
	}
}
