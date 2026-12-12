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
	Stopped map[string]bool
}

func (f *FakeDevices) Open(_ context.Context, deviceID, key, pkg string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Opens = append(f.Opens, deviceID+"/"+key+"/"+pkg)
	return f.Err
}

func (f *FakeDevices) Asleep(_ context.Context, deviceID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Stopped[deviceID]
}

func (f *FakeDevices) Reply(_ context.Context, deviceID, key, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Replies = append(f.Replies, deviceID+"/"+key)
	return f.Err
}

func (f *FakeDevices) Act(_ context.Context, deviceID, key, action string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Actions = append(f.Actions, deviceID+"/"+key+"/"+action)
	return f.Err
}
