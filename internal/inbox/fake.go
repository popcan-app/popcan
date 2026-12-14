package inbox

import (
	"context"
	"sync"
)

type FakeDevices struct {
	mu      sync.Mutex
	Replies []string
	Actions []string
	Opens   []string
	Err     error
	Stopped bool
}

func (f *FakeDevices) Open(_ context.Context, key, pkg string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Opens = append(f.Opens, key+"/"+pkg)
	return f.Err
}

func (f *FakeDevices) Asleep(context.Context) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Stopped
}

func (f *FakeDevices) Reply(_ context.Context, key, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Replies = append(f.Replies, key)
	return f.Err
}

func (f *FakeDevices) Act(_ context.Context, key, action string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Actions = append(f.Actions, key+"/"+action)
	return f.Err
}
