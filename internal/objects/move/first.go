package move

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"hash/fnv"
	"io"
	"os"
	"strconv"

	"github.com/popcan-app/popcan/internal/objects"
)

const (
	// factBoot is the start of the machine the list was last opened in, factCut that the machine went down while it was open.
	// Then its last lines may be missing.
	factBoot = "boot"
	factCut  = "cut"
)

// stranger is a file in the way that this move did not write.
type stranger struct{ name string }

func (*stranger) Error() string { return errForeign.Error() }
func (*stranger) Unwrap() error { return errForeign }

func boot() int64 {
	raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return 0
	}
	h := fnv.New64a()
	_, _ = h.Write(raw)
	return int64(h.Sum64() >> 1)
}

// unsent says that no write of this name was ever sent to the new side. Only the list a move began with knows that.
func (t *table) unsent(ctx context.Context, name string) (bool, error) {
	n, err := t.number(ctx, `SELECT EXISTS (SELECT 1 FROM facts WHERE name = ?1 AND value <> 0) AND NOT EXISTS (SELECT 1 FROM facts WHERE name = ?2 AND value <> 0)
		AND NOT EXISTS (SELECT 1 FROM names WHERE name = ?3 AND (b_tag <> '' OR loose <> 0 OR open = 1))`, factFirst, factCut, name)
	return n == 1, err
}

func (t *table) stranger(name string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.strangers == nil {
		t.strangers = map[string]bool{}
	}
	t.strangers[name] = true
	return of(sideTo, &stranger{name})
}

func (t *table) wasStranger(name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	was := t.strangers[name]
	delete(t.strangers, name)
	return was
}

// first is the condition of a write: the first one of a name must not meet a file.
func (c *copier) first(ctx context.Context, name string) (objects.Condition, error) {
	none := objects.Condition{}
	if c.list == nil || c.to.storage.Can.IfNoneMatch != objects.Yes {
		return none, nil
	}
	if unsent, err := c.list.unsent(ctx, name); err != nil || !unsent {
		return none, err
	}
	if c.list.wasStranger(name) {
		_, err := c.to.Head(ctx, c.to.bucket, name)
		if err == nil {
			return none, c.list.stranger(name)
		}
		if !errors.Is(err, objects.ErrNotFound) {
			return none, of(sideTo, err)
		}
	}
	return objects.Condition{IfNone: true}, nil
}

// sent is what was sent of a file, in pieces of part bytes with their MD5.
type sent struct {
	size, part int64
	sums       []string
	whole      bool
}

// whose finds out why a first write was refused. A storage, or a proxy before it, may have done it twice by itself, and then
// the file in the way is ours. An error leaves the name as one that was never written: the refusal itself is certain.
func (c *copier) whose(ctx context.Context, name string, s sent) (string, error) {
	if !s.whole {
		return "", c.list.stranger(name)
	}
	o, err := c.to.Head(ctx, c.to.bucket, name)
	if err != nil {
		return "", of(sideTo, err)
	}
	same := false
	if o.Size == s.size {
		if same, err = c.holds(ctx, o, s); err != nil {
			return "", of(sideTo, err)
		}
	}
	if !same {
		return "", c.list.stranger(name)
	}
	return o.ETag, nil
}

func (c *copier) holds(ctx context.Context, o objects.Object, s sent) (bool, error) {
	if o.ETag == s.sums[0] && len(s.sums) == 1 || o.ETag == joined(s.sums) {
		return true, nil
	}
	for i, want := range s.sums {
		at := int64(i) * s.part
		body, now, err := c.to.Get(ctx, c.to.bucket, o.Key, objects.Range{From: at, Length: min(s.part, s.size-at)})
		if err != nil {
			return false, err
		}
		sum := md5.New()
		_, err = io.Copy(sum, body)
		_ = body.Close()
		if err != nil {
			return false, err
		}
		if now.ETag != o.ETag || hex.EncodeToString(sum.Sum(nil)) != want {
			return false, nil
		}
	}
	return true, nil
}

// joined is the usual fingerprint of a file that was sent in parts.
func joined(sums []string) string {
	all := md5.New()
	for _, s := range sums {
		raw, _ := hex.DecodeString(s)
		_, _ = all.Write(raw)
	}
	return hex.EncodeToString(all.Sum(nil)) + "-" + strconv.Itoa(len(sums))
}
