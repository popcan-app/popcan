package skills

import (
	"context"
	"sync"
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
