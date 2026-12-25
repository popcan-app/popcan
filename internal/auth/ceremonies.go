package auth

import (
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

const (
	ceremonyTTL = 5 * time.Minute
	maxCeremony = 1024
)

// Ceremony is a passkey a browser was asked for. Visitor is who asked, for counting only.
type Ceremony struct {
	Data    webauthn.SessionData
	Name    string
	Visitor string
	// Kind, Person and Invite are those of members.
	Kind   string
	Person string
	Invite string

	expires time.Time
}

// Ceremonies keeps the pending ones in memory, each for one use. They need Now.
type Ceremonies struct {
	Now func() time.Time

	mu   sync.Mutex
	open map[string]Ceremony
}

func (c *Ceremonies) Put(x Ceremony) (string, error) {
	id, err := NewToken("")
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.Now()
	for k, o := range c.open {
		if o.expires.Before(now) {
			delete(c.open, k)
		}
	}
	if len(c.open) >= maxCeremony {
		c.makeRoom()
	}
	if c.open == nil {
		c.open = map[string]Ceremony{}
	}
	x.expires = now.Add(ceremonyTTL)
	c.open[id] = x
	return id, nil
}

// makeRoom ends the oldest ceremony of whoever has the most open.
func (c *Ceremonies) makeRoom() {
	open := map[string]int{}
	for _, o := range c.open {
		open[o.Visitor]++
	}
	oldest := ""
	for id, x := range c.open {
		o, found := c.open[oldest]
		if n, most := open[x.Visitor], open[o.Visitor]; !found || n > most || n == most && x.expires.Before(o.expires) {
			oldest = id
		}
	}
	delete(c.open, oldest)
}

func (c *Ceremonies) Take(id string) (Ceremony, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	x, ok := c.open[id]
	delete(c.open, id)
	if !ok || x.expires.Before(c.Now()) {
		return Ceremony{}, false
	}
	return x, true
}

// Forget ends every pending ceremony of a person.
func (c *Ceremonies) Forget(person string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, x := range c.open {
		if x.Person == person {
			delete(c.open, id)
		}
	}
}
