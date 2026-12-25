package fleet

import "testing"

func TestAPhoneThatJustStartedIsNotCalledBroken(t *testing.T) {
	t.Parallel()
	m, _, clock := clocked(t)
	if err := m.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	d, err := m.Seen(t.Context())
	if err != nil || d.Connected {
		t.Fatalf("%+v %v", d, err)
	}
	if !d.Booting {
		t.Error("the start is not seen")
	}
	clock.add(bootTime)
	if d, _ = m.Get(t.Context()); d.Booting {
		t.Error("a phone that never answers still starts")
	}
}
