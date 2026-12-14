package wallet

import (
	"context"
	"fmt"
	"sync"
)

type FakeRunner struct {
	mu   sync.Mutex
	Runs []string
	Err  error
}

func (f *FakeRunner) Run(_ context.Context, req ActRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	run := req.Ref + "@" + req.Item
	if req.Action != "" {
		run += "/" + req.Action
	}
	f.Runs = append(f.Runs, run)
	return f.Err
}

type FakeLauncher struct {
	mu     sync.Mutex
	Opened []string
	Err    error
}

func (f *FakeLauncher) LaunchApp(_ context.Context, pkg string, profile int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Opened = append(f.Opened, fmt.Sprintf("%s@%d", pkg, profile))
	return f.Err
}
