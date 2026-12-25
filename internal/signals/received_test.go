package signals

import (
	"context"
	"testing"
	"time"
)

func TestTheMailServersTimeCountsBeforeTheSenders(t *testing.T) {
	const none = -time.Hour
	for name, c := range map[string]struct {
		sent, received time.Duration
		ok             bool
	}{
		"the sender's clock is slow":       {10 * time.Minute, 3 * time.Second, true},
		"the sender's clock is fast":       {-10 * time.Minute, 4 * time.Minute, false},
		"an old mail after an outage":      {40 * time.Minute, 40 * time.Minute, false},
		"an old mail after a long outage":  {30 * time.Hour, 30 * time.Hour, false},
		"the mail server's clock is ahead": {0, -time.Minute, true},
		"the mail server says nothing":     {10 * time.Minute, none, false},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			ctx := context.Background()
			e.works.set(started("wk_a", "account:ma_1"))
			later(t, 5*time.Second)
			m := codeMail("mm_1", "me@example.com", "111111")
			m.Sent = clock.Add(-c.sent)
			if c.received != none {
				m.Received = clock.Add(-c.received)
			}
			e.svc.FromMail(ctx, m)
			if _, err := e.svc.Wait(ctx, "wk_a", all, Query{}, 0); (err == nil) != c.ok {
				t.Fatal(err)
			}
		})
	}
}
