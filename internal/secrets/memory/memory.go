package memory

import (
	"context"
	"strconv"
	"sync"

	"github.com/popcan-app/popcan/internal/secrets"
)

type Store struct {
	mu    sync.Mutex
	next  int
	items map[string]secrets.Secret
	Reads []string
}

func New() *Store { return &Store{items: map[string]secrets.Secret{}} }

func (m *Store) Put(_ context.Context, id string, s secrets.Secret) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.Name == "" || !secrets.ValidActor(s.By) {
		return "", secrets.ErrInvalid
	}
	if id == "" {
		if s.Value == "" {
			return "", secrets.ErrInvalid
		}
		m.next++
		id = "sec" + strconv.Itoa(m.next)
		m.items[id] = s
		return id, nil
	}
	old, ok := m.items[id]
	if !ok {
		return "", secrets.ErrNotFound
	}
	if s.Value == "" {
		s.Value = old.Value
	}
	m.items[id] = s
	return id, nil
}

func (m *Store) Value(_ context.Context, id, reader string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.items[id]
	if !ok {
		return "", secrets.ErrNotFound
	}
	m.Reads = append(m.Reads, reader)
	return s.Value, nil
}

func (m *Store) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.items, id)
	return nil
}

func (m *Store) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.items)
}
