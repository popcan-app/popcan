package contacts

import (
	"context"
	"sync"

	"github.com/popcan-app/popcan/internal/vcard"
)

type FakeSync struct {
	mu     sync.Mutex
	Books  []DeviceBook
	Pushed map[string][]vcard.Card
	Err    error
}

func (f *FakeSync) Pull(context.Context) ([]DeviceBook, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]DeviceBook(nil), f.Books...), f.Err
}

func (f *FakeSync) Push(_ context.Context, device string, card vcard.Card) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return f.Err
	}
	if f.Pushed == nil {
		f.Pushed = map[string][]vcard.Card{}
	}
	f.Pushed[device] = append(f.Pushed[device], card)
	return nil
}
