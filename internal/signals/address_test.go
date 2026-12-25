package signals

import (
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/work"
)

func TestACodeMailedToAnotherAddressIsNotHandedOver(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		to  []string
		got bool
	}{
		"another address":  {[]string{"work@work.example.org"}, false},
		"the typed one":    {[]string{"work@work.example.org", "Shop.k3x@alias.example.net"}, true},
		"nobody can tell":  {nil, true},
		"no address in it": {[]string{"undisclosed-recipients"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.works.set(holding("wk_a", nil))
			e.svc.Typed(work.With(t.Context(), &work.Work{ID: "wk_a"}), "shop.k3x@alias.example.net")
			if err := e.svc.Expect("wk_a", all, Query{Channel: ChannelMail}, time.Minute); err != nil {
				t.Fatal(err)
			}
			e.svc.FromMail(t.Context(), Mail{ID: "m1", Mailbox: "ma_1", From: "no-reply@mybank.example", To: tc.to, Subject: "Your code", Text: "Your code is 482913", Code: "482913"})
			s, err := e.svc.Wait(t.Context(), "wk_a", all, Query{Channel: ChannelMail}, 0)
			if tc.got && (err != nil || s.Code != "482913") || !tc.got && !errors.Is(err, ErrTimeout) {
				t.Fatalf("%+v %v", s, err)
			}
		})
	}
}
