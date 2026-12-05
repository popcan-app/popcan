package netdata

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/blocklist"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/traffic"
)

var ErrBlocklist = errors.New("netdata: bad block list")

type Blocklist struct {
	ID     string
	SHA256 string
	names  []string
}

func ParseBlocklist(id string, body []byte) (*Blocklist, error) {
	if !slices.Contains(netplan.Blocklists, id) || len(body) > netplan.MaxBlocklist {
		return nil, ErrBlocklist
	}
	l, err := blocklist.Decode(bytes.NewReader(body))
	if err != nil {
		return nil, ErrBlocklist
	}
	sum := sha256.Sum256(body)
	return &Blocklist{ID: id, SHA256: hex.EncodeToString(sum[:]), names: l.Domains}, nil
}

func newSuffixSet(names []string) *Blocklist {
	b := &Blocklist{}
	for _, n := range names {
		if name, ok := traffic.DNSName(strings.TrimPrefix(n, "*.")); ok {
			b.names = append(b.names, name)
		}
	}
	slices.Sort(b.names)
	b.names = slices.Compact(b.names)
	return b
}

func (b *Blocklist) Len() int { return len(b.names) }

func (b *Blocklist) Match(name string) bool {
	if b == nil || len(b.names) == 0 {
		return false
	}
	for {
		if _, ok := slices.BinarySearch(b.names, name); ok {
			return true
		}
		i := strings.IndexByte(name, '.')
		if i < 0 {
			return false
		}
		name = name[i+1:]
	}
}
