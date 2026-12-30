package skills

import (
	"context"
	"fmt"
	"sync"

	"github.com/popcan-app/popcan/internal/scripthost"
)

type life struct{ ended bool }

type lives struct {
	mu sync.RWMutex
	m  map[string]*life
}

func (l *lives) of(slug string) *life {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]*life{}
	}
	if l.m[slug] == nil {
		l.m[slug] = &life{}
	}
	return l.m[slug]
}

func (l *lives) end(slug string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if x := l.m[slug]; x != nil {
		x.ended = true
		delete(l.m, slug)
	}
}

func (l *lives) endAll() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, x := range l.m {
		x.ended = true
	}
	clear(l.m)
}

type livingArtifacts struct {
	ArtifactStore
	lives *lives
	life  *life
	hide  func([]byte) []byte
}

func (a livingArtifacts) Put(ctx context.Context, slug string, art SkillArtifact, content []byte) (SkillArtifact, error) {
	a.lives.mu.RLock()
	defer a.lives.mu.RUnlock()
	if a.life.ended {
		return SkillArtifact{}, ErrNotFound
	}
	if a.hide != nil {
		content = a.hide(content)
	}
	return a.ArtifactStore.Put(ctx, slug, art, content)
}

// livingStorage lets a run write no file once its skill is deleted.
func (s *Service) livingStorage(m scripthost.Module, slug string) scripthost.Module {
	life, f := s.lives.of(slug), m["write"]
	write := f.Call
	f.Call = func(ctx context.Context, a []any) (any, error) {
		s.lives.mu.RLock()
		defer s.lives.mu.RUnlock()
		if life.ended {
			return nil, fmt.Errorf("%w: the skill was deleted", scripthost.ErrScript)
		}
		return write(ctx, a)
	}
	m["write"] = f
	return m
}
