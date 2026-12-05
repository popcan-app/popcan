package wallet

import (
	"context"
	"sync"
)

type FakeRunner struct {
	mu   sync.Mutex
	Runs []string
	Err  error
}

func (f *FakeRunner) Run(_ context.Context, ref, itemID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Runs = append(f.Runs, ref+"@"+itemID)
	return f.Err
}
