package fleet

import (
	"sync"
	"testing"
)

func TestAConnectionIsStartedBeforeAnybodyCanDropIt(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.create(t)
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := e.p.Get(ctx, PhoneID)
	if err != nil {
		t.Fatal(err)
	}
	for range 100 {
		var wg sync.WaitGroup
		wg.Go(func() { e.m.ensure(ctx, PhoneID, d) })
		for range 4 {
			wg.Go(func() {
				for range 500 {
					e.m.drop(PhoneID)
				}
			})
		}
		wg.Wait()
	}
}
