package assets

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

var (
	ErrHash     = errors.New("assets: content does not match its hash")
	ErrTooLarge = errors.New("assets: asset too large")
	ErrMissing  = errors.New("assets: not cached")
)

const (
	DefaultCap     = 64 << 20
	DefaultMaxItem = 4 << 20
	DefaultMaxN    = 2048
	suffix         = ".asset"
)

type entry struct {
	size int64
	used time.Time
}

type Cache struct {
	dir     string
	cap     int64
	maxItem int64
	maxN    int
	now     func() time.Time

	mu    sync.Mutex
	items map[string]entry
	total int64
}

type Options struct {
	Dir     string
	Cap     int64
	MaxItem int64
	MaxN    int
	Now     func() time.Time
}

func ValidHash(sha string) bool {
	if len(sha) != sha256.Size*2 {
		return false
	}
	for i := range len(sha) {
		c := sha[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func Open(o Options) (*Cache, error) {
	if o.Cap <= 0 {
		o.Cap = DefaultCap
	}
	if o.MaxItem <= 0 {
		o.MaxItem = DefaultMaxItem
	}
	if o.MaxN <= 0 {
		o.MaxN = DefaultMaxN
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, err
	}
	c := &Cache{dir: o.Dir, cap: o.Cap, maxItem: o.MaxItem, maxN: o.MaxN, now: o.Now, items: map[string]entry{}}
	des, err := os.ReadDir(o.Dir)
	if err != nil {
		return nil, err
	}
	for _, de := range des {
		name := de.Name()
		sha, ok := cutSuffix(name)
		info, err := de.Info()
		if !ok || err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > c.maxItem {
			_ = os.Remove(filepath.Join(o.Dir, name))
			continue
		}
		c.items[sha] = entry{size: info.Size(), used: info.ModTime()}
		c.total += info.Size()
	}
	c.mu.Lock()
	c.evict("")
	c.mu.Unlock()
	return c, nil
}

func cutSuffix(name string) (string, bool) {
	if len(name) != sha256.Size*2+len(suffix) || name[sha256.Size*2:] != suffix {
		return "", false
	}
	sha := name[:sha256.Size*2]
	return sha, ValidHash(sha)
}

func (c *Cache) path(sha string) string { return filepath.Join(c.dir, sha+suffix) }

func (c *Cache) MaxItem() int64 { return c.maxItem }

func (c *Cache) Get(sha string) ([]byte, error) {
	if !ValidHash(sha) {
		return nil, ErrMissing
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[sha]
	if !ok {
		return nil, ErrMissing
	}
	raw, err := os.ReadFile(c.path(sha))
	sum := sha256.Sum256(raw)
	if err != nil || int64(len(raw)) != e.size || hex.EncodeToString(sum[:]) != sha {
		c.drop(sha)
		return nil, ErrMissing
	}
	now := c.now()
	e.used = now
	c.items[sha] = e
	_ = os.Chtimes(c.path(sha), now, now)
	return raw, nil
}

func (c *Cache) Put(sha string, data []byte) error {
	if int64(len(data)) > c.maxItem {
		return ErrTooLarge
	}
	sum := sha256.Sum256(data)
	if !ValidHash(sha) || len(data) == 0 || hex.EncodeToString(sum[:]) != sha {
		return ErrHash
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[sha]; ok {
		return nil
	}
	tmp, err := os.CreateTemp(c.dir, "tmp-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmp.Name())
		return errors.Join(werr, cerr)
	}
	if err := os.Rename(tmp.Name(), c.path(sha)); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	now := c.now()
	_ = os.Chtimes(c.path(sha), now, now)
	c.items[sha] = entry{size: int64(len(data)), used: now}
	c.total += int64(len(data))
	c.evict(sha)
	return nil
}

func (c *Cache) Retain(keep func(sha string) bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for sha := range c.items {
		if !keep(sha) {
			c.drop(sha)
		}
	}
}

func (c *Cache) Clear() {
	c.Retain(func(string) bool { return false })
}

func (c *Cache) Usage() (n int, bytes int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.items), c.total
}

func (c *Cache) drop(sha string) {
	if e, ok := c.items[sha]; ok {
		c.total -= e.size
		delete(c.items, sha)
	}
	_ = os.Remove(c.path(sha))
}

func (c *Cache) evict(keep string) {
	if c.total <= c.cap && len(c.items) <= c.maxN {
		return
	}
	type kv struct {
		sha string
		e   entry
	}
	all := make([]kv, 0, len(c.items))
	for sha, e := range c.items {
		if sha != keep {
			all = append(all, kv{sha, e})
		}
	}
	slices.SortFunc(all, func(a, b kv) int { return cmp.Or(a.e.used.Compare(b.e.used), cmp.Compare(a.sha, b.sha)) })
	for _, it := range all {
		if c.total <= c.cap && len(c.items) <= c.maxN {
			return
		}
		c.drop(it.sha)
	}
}
