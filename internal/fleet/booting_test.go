package fleet

import (
	"testing"
	"time"
)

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

func TestThePausesBetweenTriesStayShortWhileThePhoneStarts(t *testing.T) {
	t.Parallel()
	m, _, clock := clocked(t)
	if err := m.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	c, err := m.conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for wait, want := range map[time.Duration]time.Duration{backoffMin: backoffMin, 8 * time.Second: 4 * time.Second, time.Minute: 4 * time.Second} {
		if got := c.pause(wait); got != want {
			t.Errorf("starting, %v: %v", wait, got)
		}
	}
	clock.add(bootTime)
	for wait, want := range map[time.Duration]time.Duration{8 * time.Second: 8 * time.Second, time.Minute: 30 * time.Second} {
		if got := c.pause(wait); got != want {
			t.Errorf("later, %v: %v", wait, got)
		}
	}
}
