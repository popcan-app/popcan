package network

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store/db"
)

type dnsKey struct{ day, domain string }

type hourKey struct {
	day  string
	hour int
}

type hourAgg struct{ queries, blocked, ms int64 }

type netKey struct{ day, exit string }

type netAgg struct{ bytes, conns int64 }

type ruleKey struct{ day, rule string }

type counts struct {
	dns   map[dnsKey][2]int64
	hours map[hourKey]hourAgg
	net   map[netKey]netAgg
	rules map[ruleKey]int64
}

func newCounts() counts {
	return counts{dns: map[dnsKey][2]int64{}, hours: map[hourKey]hourAgg{}, net: map[netKey]netAgg{}, rules: map[ruleKey]int64{}}
}

func (c counts) empty() bool { return len(c.dns)+len(c.hours)+len(c.net)+len(c.rules) == 0 }

func (c counts) add(o counts) {
	for k, v := range o.dns {
		w := c.dns[k]
		c.dns[k] = [2]int64{w[0] + v[0], w[1] + v[1]}
	}
	for k, v := range o.hours {
		w := c.hours[k]
		c.hours[k] = hourAgg{queries: w.queries + v.queries, blocked: w.blocked + v.blocked, ms: w.ms + v.ms}
	}
	for k, v := range o.net {
		w := c.net[k]
		c.net[k] = netAgg{bytes: w.bytes + v.bytes, conns: w.conns + v.conns}
	}
	for k, v := range o.rules {
		c.rules[k] += v
	}
}

// fold puts the names a day has no room for under OtherDomain. It only reads the database, so nobody who writes waits for it.
func (c counts) fold(ctx context.Context, q *db.Queries) error {
	keys := slices.SortedFunc(maps.Keys(c.dns), func(a, b dnsKey) int {
		return cmp.Or(cmp.Compare(a.day, b.day), cmp.Compare(a.domain, b.domain))
	})
	perDay := map[string]int64{}
	for _, k := range keys {
		if k.domain == OtherDomain {
			continue
		}
		has, err := q.HasDNSDomain(ctx, db.HasDNSDomainParams{Day: k.day, Device: fleet.PhoneID, Domain: k.domain})
		if err != nil {
			return err
		}
		if has != 0 {
			continue
		}
		n, ok := perDay[k.day]
		if !ok {
			if n, err = q.CountDNSDomains(ctx, db.CountDNSDomainsParams{Day: k.day, Device: fleet.PhoneID}); err != nil {
				return err
			}
		}
		if n < DNSDomainsPerDay-1 {
			perDay[k.day] = n + 1
			continue
		}
		perDay[k.day] = n
		other := dnsKey{day: k.day, domain: OtherDomain}
		v, w := c.dns[k], c.dns[other]
		c.dns[other] = [2]int64{v[0] + w[0], v[1] + w[1]}
		delete(c.dns, k)
	}
	return nil
}

func (c counts) store(ctx context.Context, q *db.Queries) error {
	for k, v := range c.dns {
		if err := q.AddDNSDaily(ctx, db.AddDNSDailyParams{Day: k.day, Device: fleet.PhoneID, Domain: k.domain, Queries: v[0], Blocked: v[1]}); err != nil {
			return err
		}
	}
	for k, v := range c.hours {
		if err := q.AddDNSHourly(ctx, db.AddDNSHourlyParams{Day: k.day, Hour: int64(k.hour), Device: fleet.PhoneID, Queries: v.queries, Blocked: v.blocked, TotalMs: v.ms}); err != nil {
			return err
		}
	}
	for k, v := range c.net {
		if err := q.AddNetDaily(ctx, db.AddNetDailyParams{Day: k.day, Device: fleet.PhoneID, Exit: k.exit, Bytes: v.bytes, Connections: v.conns}); err != nil {
			return err
		}
	}
	for k, v := range c.rules {
		if err := q.AddRuleHits(ctx, db.AddRuleHitsParams{Day: k.day, Rule: k.rule, Hits: v}); err != nil {
			return err
		}
	}
	return nil
}

// Flush stores the counts gathered since the last one, all of them or none; what is not stored waits for the next.
func (s *Service) Flush(ctx context.Context) error {
	p := s.np
	p.flushMu.Lock()
	defer p.flushMu.Unlock()
	cut := s.now().In(s.loc(ctx)).AddDate(0, 0, -(StatsDays - 1)).Format(time.DateOnly)
	p.mu.Lock()
	c, prune := p.counts, p.pruned != cut
	if c.empty() && !prune {
		p.mu.Unlock()
		return nil
	}
	p.counts = newCounts()
	p.mu.Unlock()
	err := c.fold(ctx, s.q)
	if err == nil {
		err = s.st.Tx(ctx, func(q *db.Queries) error {
			if err := c.store(ctx, q); err != nil || !prune {
				return err
			}
			return errors.Join(q.PruneDNSDaily(ctx, cut), q.PruneDNSHourly(ctx, cut), q.PruneNetDaily(ctx, cut), q.PruneRuleDaily(ctx, cut))
		})
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil {
		p.add(c)
		return err
	}
	p.pruned = cut
	return nil
}
