package sipua

import (
	"fmt"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/voice"
	"github.com/popcan-app/popcan/internal/voice/sipua/siptest"
)

func TestManyLeftContactsFitIntoPackets(t *testing.T) {
	t.Parallel()
	f := siptest.New(t, siptest.Options{Challenge: true, Keeps: true})
	a := f.Account(siptest.ID, false)
	p := newPhone(t, Options{}, f)
	var left []string
	for i := range maxBindings - 1 {
		left = append(left, fmt.Sprintf("sip:%s@192.168.178.23:%d;transport=tcp", newToken(), 50000+i))
	}
	line := (&trunk{acc: a}).line()
	p.bindings.change(line, 0, nil, left, time.Now().Add(10*time.Minute))
	f.Grant(2)
	if err := p.Configure(t.Context(), voice.Config{Trunks: []voice.Account{a}}); err != nil {
		t.Fatal(err)
	}
	waitRegistered(t, p)
	soon(t, "end of the old contacts", func() bool { return len(p.bindings.list(line, 1)) == 1 })
}
