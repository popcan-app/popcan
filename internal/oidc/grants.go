package oidc

import (
	"crypto/rand"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
)

const (
	codeLife  = time.Minute
	tokenLife = 10 * time.Minute
	idLife    = 5 * time.Minute

	// A browser that asks for the third time within circleTime goes round in a circle.
	circleTime = time.Minute
	circleMost = 3
	// unfetched is how long an app may take for a code before the next question of the same browser counts as a circle. Two
	// tabs that open at once are none.
	unfetched = 3 * time.Second

	maxPerPerson = 16
)

// grant is what somebody said yes to by opening an app. It belongs to that app alone.
type grant struct {
	app       string
	who       Who
	claims    Claims
	back      string
	challenge string
	nonce     string
	from      From
	at        time.Time
	until     time.Time
	// code is the one a token was made for.
	code string
}

type asker struct {
	app string
	who Who
}

type round struct {
	times []time.Time
	// code is the last one while nobody fetched it.
	code string
}

type grants struct {
	mu     sync.Mutex
	codes  map[string]grant
	tokens map[string]grant
	rounds map[asker]round
	ended  map[string]int
}

// turn is compared by put: what was asked before an End gets no code after it.
func (g *grants) turn(app string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.ended[app]
}

func (g *grants) end(app string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ended == nil {
		g.ended = map[string]int{}
	}
	g.ended[app]++
	of := func(_ string, x grant) bool { return x.app == app }
	deleteFunc(g.codes, of)
	deleteFunc(g.tokens, of)
	deleteFunc(g.rounds, func(a asker, _ round) bool { return a.app == app })
}

func deleteFunc[K comparable, V any](m map[K]V, del func(K, V) bool) {
	for k, v := range m {
		if del(k, v) {
			delete(m, k)
		}
	}
}

// keep adds one, and drops what is over and the oldest of somebody who has too many.
func keep(m map[string]grant, secret string, x grant, now time.Time) map[string]grant {
	if m == nil {
		m = map[string]grant{}
	}
	mine, first := 0, ""
	for k, o := range m {
		switch {
		case !now.Before(o.until):
			delete(m, k)
		case o.app == x.app && o.who == x.who:
			mine++
			if first == "" || o.until.Before(m[first].until) {
				first = k
			}
		}
	}
	if mine >= maxPerPerson {
		delete(m, first)
	}
	m[auth.HashToken(secret)] = x
	return m
}

// put makes a code, unless the browser goes round in a circle. A circle that was told of is forgotten, so that "Try again" does.
func (g *grants) put(x grant, turn int) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ended[x.app] != turn {
		return "", ErrOff
	}
	key, r := asker{x.app, x.who}, round{}
	if x.from == Browser {
		if g.rounds == nil {
			g.rounds = map[asker]round{}
		}
		deleteFunc(g.rounds, func(_ asker, o round) bool { return x.at.Sub(o.times[len(o.times)-1]) >= circleTime })
		r = g.rounds[key]
		waits := r.code != "" && x.at.Sub(r.times[len(r.times)-1]) >= unfetched
		r.times = slices.DeleteFunc(slices.Clone(r.times), func(t time.Time) bool { return x.at.Sub(t) >= circleTime })
		if waits || len(r.times)+1 >= circleMost {
			delete(g.rounds, key)
			return "", ErrCircle
		}
	}
	x.until = x.at.Add(codeLife)
	code := rand.Text()
	g.codes = keep(g.codes, code, x, x.at)
	if x.from == Browser {
		g.rounds[key] = round{times: append(r.times, x.at), code: auth.HashToken(code)}
	}
	return code, nil
}

// code looks at one and leaves it. One that is not there, but was spent, ends what was made with it.
func (g *grants) code(code, app string, now time.Time) (grant, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	key := auth.HashToken(code)
	x, ok := g.codes[key]
	if !ok {
		deleteFunc(g.tokens, func(_ string, t grant) bool { return t.app == app && t.code == key })
	}
	return x, ok && x.app == app && now.Before(x.until)
}

// spend takes a code once and makes the token in the same moment, so that End between the two leaves neither.
func (g *grants) spend(code, token string, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	key := auth.HashToken(code)
	x, ok := g.codes[key]
	if !ok {
		return false
	}
	delete(g.codes, key)
	if of := (asker{x.app, x.who}); g.rounds[of].code == key {
		r := g.rounds[of]
		r.code = ""
		g.rounds[of] = r
	}
	x.code, x.until = key, now.Add(tokenLife)
	g.tokens = keep(g.tokens, token, x, now)
	return true
}

func (g *grants) token(token, app string, now time.Time) (grant, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	x, ok := g.tokens[auth.HashToken(token)]
	return x, ok && x.app == app && now.Before(x.until)
}
