package publish

import (
	"net/http"
	"sync"
	"time"
)

const (
	// OpensPerMinute is how often one visitor may open pages, links that lead nowhere counted too, and AllOpensPerMinute how
	// often all of them together.
	OpensPerMinute    = 120
	AllOpensPerMinute = 3000
)

// opens counts by minute. It holds no more visitors than AllOpensPerMinute lets in.
type opens struct {
	mu     sync.Mutex
	minute int64
	all    int
	by     map[string]int
}

// take answers how long to wait, or 0 when the page may be opened.
func (o *opens) take(visitor string, now time.Time) time.Duration {
	o.mu.Lock()
	defer o.mu.Unlock()
	if minute := now.Unix() / 60; minute != o.minute || o.by == nil {
		o.minute, o.all, o.by = minute, 0, map[string]int{}
	}
	if o.all >= AllOpensPerMinute || o.by[visitor] >= OpensPerMinute {
		return time.Duration(60-now.Unix()%60) * time.Second
	}
	o.all++
	o.by[visitor]++
	return 0
}

func reading(r *http.Request) bool { return r.Method == http.MethodGet || r.Method == http.MethodHead }
