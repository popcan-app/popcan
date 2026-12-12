package skills

import (
	"context"
	"crypto/sha256"
	"math"
	"sync"

	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/sharpen"
)

const trailCap = 32

type origin struct {
	device  string
	display int
	scale   float64
	crop    bool
	w, h    float64
}

type trail struct {
	mu    sync.Mutex
	seen  map[[32]byte]origin
	order [][32]byte
}

func newTrail() *trail { return &trail{seen: map[[32]byte]origin{}} }

func (t *trail) note(b64 string, o origin) {
	if t == nil || b64 == "" {
		return
	}
	k := sha256.Sum256([]byte(b64))
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.seen[k]; !ok {
		if len(t.order) >= trailCap {
			delete(t.seen, t.order[0])
			t.order = t.order[1:]
		}
		t.order = append(t.order, k)
	}
	t.seen[k] = o
}

func (t *trail) find(b64 string) (origin, bool) {
	if t == nil {
		return origin{}, false
	}
	k := sha256.Sum256([]byte(b64))
	t.mu.Lock()
	defer t.mu.Unlock()
	o, ok := t.seen[k]
	return o, ok
}

func (t *trail) cropped(src, out string, w, h int) {
	if o, ok := t.find(src); ok {
		o.crop, o.w, o.h = true, float64(w)*o.scale, float64(h)*o.scale
		t.note(out, o)
	}
}

func (t *trail) sharpen(ctx context.Context, sh *sharpen.Service, owner, b64 string, saved assets.Asset) assets.Asset {
	o, ok := t.find(b64)
	if !ok || !o.crop || sh == nil {
		return saved
	}
	return sh.Request(ctx, sharpen.Job{Asset: saved.ID, Owner: owner, Device: o.device, Display: o.display, Width: int(math.Round(o.w)), Height: int(math.Round(o.h))}, saved)
}

func b64Arg(args []any, i int) string {
	if i >= len(args) {
		return ""
	}
	switch v := args[i].(type) {
	case string:
		return v
	case map[string]any:
		s, _ := v["data"].(string)
		return s
	}
	return ""
}
