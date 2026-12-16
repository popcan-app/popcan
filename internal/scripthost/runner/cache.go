package runner

import (
	"bytes"
	lru "container/list"
	"crypto/sha256"
	"encoding/json"
	"sync"
)

const maxCached = 16 << 20

type answerKey [sha256.Size]byte

type answer struct {
	key  answerKey
	body []byte
}

// answers keeps what static checks of unchanged files answered, the least recently used going first.
type answers struct {
	mu    sync.Mutex
	order lru.List
	items map[answerKey]*lru.Element
	size  int
	limit int
}

func newAnswers(limit int) *answers {
	return &answers{items: map[answerKey]*lru.Element{}, limit: limit}
}

func keyOf(r request) (answerKey, bool) {
	b, err := json.Marshal(r)
	return sha256.Sum256(b), err == nil
}

func (a *answers) get(k answerKey) (message, bool) {
	a.mu.Lock()
	e, ok := a.items[k]
	var body []byte
	if ok {
		a.order.MoveToFront(e)
		body = e.Value.(answer).body
	}
	a.mu.Unlock()
	var m message
	if !ok || json.Unmarshal(body, &m) != nil {
		return message{}, false
	}
	return m, true
}

func (a *answers) put(k answerKey, m message) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(m) != nil || b.Len() > a.limit/4 {
		return
	}
	body := b.Bytes()
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.items[k]; ok {
		return
	}
	a.items[k] = a.order.PushFront(answer{k, body})
	a.size += len(body)
	for a.size > a.limit {
		last := a.order.Back()
		old := a.order.Remove(last).(answer)
		delete(a.items, old.key)
		a.size -= len(old.body)
	}
}
