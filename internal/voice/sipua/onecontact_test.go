package sipua

import (
	"strconv"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
)

func TestTheOldContactMakesRoomForTheNewOne(t *testing.T) {
	t.Parallel()
	for _, code := range []int{403, 503} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			t.Parallel()
			f := siptest.New(t, siptest.Options{OneContact: code})
			p := newPhone(t, Options{}, f)
			if err := p.Configure(t.Context(), f.SecureConfig()); err != nil {
				t.Fatal(err)
			}
			waitRegistered(t, p)
			for range 2 {
				before, _ := f.Bound()
				f.Drop()
				soon(t, "registration of the new contact", func() bool { c, _ := f.Bound(); return c != before })
				waitRegistered(t, p)
				if contact, source := f.Bound(); contact != source || f.Bindings() != 1 {
					t.Fatalf("contact %s, connection %s, %d bindings", contact, source, f.Bindings())
				}
			}
		})
	}
}

func TestTheContactOfAnotherPhoneIsLeftAlone(t *testing.T) {
	t.Parallel()
	f := siptest.New(t, siptest.Options{OneContact: 403})
	p := newPhone(t, Options{RetryMin: 50 * time.Millisecond, RetryMax: time.Minute}, f)
	if err := p.Configure(t.Context(), f.SecureConfig()); err != nil {
		t.Fatal(err)
	}
	waitRegistered(t, p)
	f.Bind("desk")
	was := f.Registers()
	f.Drop()
	soon(t, "refusal", func() bool {
		r := p.Registrations()[0]
		return r.State == voice.RegFailed && r.Error == voice.RegAuth
	})
	if f.Token() != "desk" || f.Bindings() != 1 {
		t.Fatal("another phone lost its registration")
	}
	if n := f.Registers() - was; n < 2 || n > 4 {
		t.Fatalf("%d registrations", n)
	}
}
