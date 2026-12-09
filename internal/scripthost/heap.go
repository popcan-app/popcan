package scripthost

import (
	"context"
	"runtime/metrics"
	"sync"
	"time"

	"github.com/dop251/goja"
)

type HeapGuard struct {
	limit uint64
	read  func() uint64
	mu    sync.Mutex
	vms   map[*goja.Runtime]struct{}
	trips int
}

func NewHeapGuard(limitBytes uint64, read func() uint64) *HeapGuard {
	if read == nil {
		read = HeapBytes
	}
	return &HeapGuard{limit: limitBytes, read: read, vms: map[*goja.Runtime]struct{}{}}
}

func HeapBytes() uint64 {
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(s)
	if s[0].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return s[0].Value.Uint64()
}

func (g *HeapGuard) watch(vm *goja.Runtime) func() {
	g.mu.Lock()
	g.vms[vm] = struct{}{}
	g.mu.Unlock()
	return func() {
		g.mu.Lock()
		delete(g.vms, vm)
		g.mu.Unlock()
	}
}

func (g *HeapGuard) Check() int {
	if g.limit == 0 || g.read() <= g.limit {
		return 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for vm := range g.vms {
		vm.Interrupt(ErrTooLarge)
	}
	g.trips++
	return len(g.vms)
}

func (g *HeapGuard) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			g.Check()
		}
	}
}
