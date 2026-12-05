package deviceapitest

import (
	"maps"
	"slices"
	"strconv"
	"sync"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

type bookEntry struct {
	local     int
	contact   deviceapi.Contact
	version   int
	dirty     bool
	deleted   bool
	createdBy []string
}

type contactBook struct {
	mu      sync.Mutex
	next    int
	entries map[int]*bookEntry
	ids     map[string]int
}

func newContactBook() *contactBook {
	return &contactBook{next: 1, entries: map[int]*bookEntry{}, ids: map[string]int{}}
}

func (b *contactBook) sorted() []*bookEntry {
	out := make([]*bookEntry, 0, len(b.entries))
	for _, k := range slices.Sorted(maps.Keys(b.entries)) {
		out = append(out, b.entries[k])
	}
	return out
}

func (b *contactBook) byID(id string) *bookEntry {
	if n, ok := b.ids[id]; ok {
		if e, ok := b.entries[n]; ok && e.contact.ID == id {
			return e
		}
	}
	return nil
}

func (b *contactBook) remove(e *bookEntry) {
	delete(b.entries, e.local)
	if b.ids[e.contact.ID] == e.local {
		delete(b.ids, e.contact.ID)
	}
}

func ref(n int) deviceapi.Ref { return deviceapi.Ref(strconv.Itoa(n)) }

func local(r deviceapi.Ref) int {
	n, err := strconv.Atoi(string(r))
	if err != nil {
		return -1
	}
	return n
}

func (s *Server) DeviceContactAdd(c deviceapi.Contact, createdBy ...string) deviceapi.Ref {
	return s.DeviceContactsAdd([]deviceapi.Contact{c}, createdBy...)[0]
}

func (s *Server) DeviceContactsAdd(cs []deviceapi.Contact, createdBy ...string) []deviceapi.Ref {
	b := s.book
	b.mu.Lock()
	out := make([]deviceapi.Ref, 0, len(cs))
	for _, c := range cs {
		c.ID, c.Version = "", ""
		b.entries[b.next] = &bookEntry{local: b.next, contact: c, version: 1, dirty: true, createdBy: createdBy}
		out = append(out, ref(b.next))
		b.next++
	}
	b.mu.Unlock()
	s.Emit("contacts.changed", map[string]bool{"dirty": true})
	return out
}

func (s *Server) DeviceContactEdit(r deviceapi.Ref, f func(*deviceapi.Contact)) bool {
	b := s.book
	b.mu.Lock()
	e, ok := b.entries[local(r)]
	if ok {
		id, ver := e.contact.ID, e.contact.Version
		f(&e.contact)
		e.contact.ID, e.contact.Version = id, ver
		e.version++
		e.dirty = true
	}
	b.mu.Unlock()
	if ok {
		s.Emit("contacts.changed", map[string]bool{"dirty": true})
	}
	return ok
}

func (s *Server) DeviceContactDelete(r deviceapi.Ref) bool {
	b := s.book
	b.mu.Lock()
	e, ok := b.entries[local(r)]
	if ok {
		e.deleted, e.dirty = true, true
		e.version++
	}
	b.mu.Unlock()
	if ok {
		s.Emit("contacts.changed", map[string]bool{"dirty": true})
	}
	return ok
}

func (s *Server) DeviceContacts() []deviceapi.ListedContact {
	b := s.book
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []deviceapi.ListedContact{}
	for _, e := range b.sorted() {
		if e.deleted {
			continue
		}
		c := e.contact
		out = append(out, deviceapi.ListedContact{LocalID: ref(e.local), ID: c.ID, Version: c.Version, Contact: &c})
	}
	return out
}

func (e *bookEntry) change() map[string]any {
	ch := map[string]any{"localId": e.local, "localVersion": e.version, "deleted": e.deleted}
	if e.contact.ID != "" {
		ch["id"], ch["version"] = e.contact.ID, e.contact.Version
	}
	if !e.deleted {
		ch["contact"] = e.contact
	}
	if len(e.createdBy) > 0 && e.contact.ID == "" {
		ch["createdBy"] = e.createdBy
	}
	return ch
}

func (s *Server) contactHandlers() {
	b := s.book
	s.handlers["contacts.push"] = func(c *Call) (any, error) {
		var p struct {
			Contacts []deviceapi.Contact `json:"contacts"`
		}
		if err := decode(c, &p); err != nil || len(p.Contacts) > deviceapi.MaxContactsBatch {
			return nil, bad()
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		items := []map[string]any{}
		up, del := 0, 0
		for _, x := range p.Contacts {
			if x.ID == "" {
				return nil, bad()
			}
			e := b.byID(x.ID)
			if x.Deleted {
				if e != nil {
					b.remove(e)
				}
				del++
				items = append(items, map[string]any{"id": x.ID, "deleted": true})
				continue
			}
			if e == nil {
				e = &bookEntry{local: b.next, version: 1}
				b.entries[b.next] = e
				b.next++
			}
			e.contact, e.dirty, e.deleted, e.createdBy = x, false, false, nil
			e.version++
			b.ids[x.ID] = e.local
			up++
			items = append(items, map[string]any{"id": x.ID, "localId": e.local})
		}
		return map[string]any{"upserted": up, "deleted": del, "items": items}, nil
	}
	s.handlers["contacts.pull"] = func(c *Call) (any, error) {
		p := struct {
			Limit int `json:"limit"`
		}{Limit: 100}
		if err := decode(c, &p); err != nil || p.Limit < 1 || p.Limit > deviceapi.MaxContactsBatch {
			return nil, bad()
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		changes := []map[string]any{}
		more := false
		for _, e := range b.sorted() {
			if !e.dirty {
				continue
			}
			if len(changes) == p.Limit {
				more = true
				break
			}
			changes = append(changes, e.change())
		}
		return map[string]any{"changes": changes, "more": more}, nil
	}
	s.handlers["contacts.ack"] = func(c *Call) (any, error) {
		var p struct {
			Items []deviceapi.ContactAck `json:"items"`
		}
		if err := decode(c, &p); err != nil || len(p.Items) > deviceapi.MaxContactsBatch {
			return nil, bad()
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		acked, stale := 0, []int{}
		for _, a := range p.Items {
			e, ok := b.entries[local(a.LocalID)]
			if !ok {
				continue
			}
			if ref(e.version) != a.LocalVersion {
				stale = append(stale, e.local)
				continue
			}
			acked++
			if e.deleted {
				b.remove(e)
				continue
			}
			if a.ID != "" {
				e.contact.ID = a.ID
				b.ids[a.ID] = e.local
			}
			e.contact.Version, e.dirty, e.createdBy = a.Version, false, nil
		}
		return map[string]any{"acked": acked, "stale": stale}, nil
	}
	s.handlers["contacts.list"] = func(c *Call) (any, error) {
		p := struct {
			Offset int `json:"offset"`
			Limit  int `json:"limit"`
		}{Limit: 100}
		if err := decode(c, &p); err != nil || p.Offset < 0 || p.Limit < 1 || p.Limit > deviceapi.MaxContactsBatch {
			return nil, bad()
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		live := []*bookEntry{}
		for _, e := range b.sorted() {
			if !e.deleted {
				live = append(live, e)
			}
		}
		out := []map[string]any{}
		for i := p.Offset; i < len(live) && len(out) < p.Limit; i++ {
			e := live[i]
			item := map[string]any{"localId": e.local, "contact": e.contact}
			if e.contact.ID != "" {
				item["id"], item["version"] = e.contact.ID, e.contact.Version
			}
			out = append(out, item)
		}
		return map[string]any{"contacts": out, "total": len(live)}, nil
	}
	s.handlers["contacts.reset"] = func(*Call) (any, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		n := len(b.entries)
		clear(b.entries)
		clear(b.ids)
		return map[string]int{"deleted": n}, nil
	}
}
