package runner

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

func TestAnswersAreBounded(t *testing.T) {
	t.Parallel()
	a := newAnswers(4000)
	big := func(n int) message { return message{Meta: json.RawMessage(`"` + strings.Repeat("x", n) + `"`)} }
	key := func(i int) answerKey {
		k, _ := keyOf(request{Op: opLint, Entry: strconv.Itoa(i)})
		return k
	}
	a.put(key(0), big(2000))
	if _, ok := a.get(key(0)); ok {
		t.Error("an answer over a quarter of the cache was kept")
	}
	for i := range 100 {
		a.put(key(i), big(400))
		if i > 0 {
			if _, ok := a.get(key(1)); !ok {
				t.Fatalf("the answer in use was dropped at %d", i)
			}
		}
	}
	sum := 0
	for e := a.order.Front(); e != nil; e = e.Next() {
		sum += len(e.Value.(answer).body)
	}
	if a.size != sum || sum > 4000 || len(a.items) != a.order.Len() {
		t.Errorf("size %d, real %d, %d items, %d in order", a.size, sum, len(a.items), a.order.Len())
	}
	if m, ok := a.get(key(99)); !ok || !bytes.Equal(m.Meta, big(400).Meta) {
		t.Error("the newest answer is not there")
	}
}
