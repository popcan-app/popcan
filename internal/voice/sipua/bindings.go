package sipua

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/emiago/sipgo/sip"
)

const (
	maxBindings     = 8
	maxBindingURI   = 512
	maxBindingsFile = 256 << 10
)

// binding is a contact of ours that a server may still have.
type binding struct {
	URI   string    `json:"uri"`
	Until time.Time `json:"until"`
	age   uint64
}

// bindings outlive a trunk, and with a file also the process, so that the next one can take them back.
type bindings struct {
	path string
	log  *slog.Logger
	now  func() time.Time

	mu    sync.Mutex
	lines map[string][]binding
}

func openBindings(path string, log *slog.Logger, now func() time.Time) *bindings {
	b := &bindings{path: path, log: log, now: now, lines: map[string][]binding{}}
	if path == "" {
		return b
	}
	f, err := os.Open(path)
	if err != nil {
		return b
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxBindingsFile))
	if err != nil || json.Unmarshal(data, &b.lines) != nil || b.lines == nil {
		b.lines = map[string][]binding{}
	}
	return b
}

func (b *bindings) list(line string, age uint64) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for _, x := range b.lines[line] {
		if x.age <= age && b.now().Before(x.Until) {
			out = append(out, x.URI)
		}
	}
	return out
}

func (b *bindings) change(line string, age uint64, drop, add []string, until time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	keep := slices.DeleteFunc(slices.Clone(b.lines[line]), func(x binding) bool {
		return !now.Before(x.Until) || slices.Contains(drop, x.URI) || slices.Contains(add, x.URI)
	})
	for _, uri := range add {
		if len(uri) <= maxBindingURI {
			keep = append(keep, binding{URI: uri, Until: until, age: age})
		}
	}
	keep = keep[max(0, len(keep)-maxBindings):]
	b.lines[line] = keep
	for k, l := range b.lines {
		if !slices.ContainsFunc(l, func(x binding) bool { return now.Before(x.Until) }) {
			delete(b.lines, k)
		}
	}
	if b.path == "" {
		return
	}
	if len(b.lines) == 0 {
		b.drop()
		return
	}
	data, err := json.Marshal(b.lines)
	if err == nil {
		err = os.WriteFile(b.path+".tmp", data, 0o600)
	}
	if err == nil {
		err = os.Rename(b.path+".tmp", b.path)
	}
	if err != nil {
		b.log.Warn("sipua: contacts not stored")
	}
}

func (b *bindings) forget() {
	b.mu.Lock()
	defer b.mu.Unlock()
	clear(b.lines)
	b.drop()
}

func (b *bindings) drop() {
	if b.path == "" {
		return
	}
	if err := os.Remove(b.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		b.log.Warn("sipua: contacts not removed")
	}
}

func endContacts(req *sip.Request, uris []string) {
	for _, uri := range uris {
		h := &sip.ContactHeader{Params: sip.NewParams()}
		if sip.ParseUri(uri, &h.Address) != nil || h.Address.Wildcard {
			continue
		}
		h.Params.Add("expires", "0")
		req.AppendHeader(h)
	}
}
