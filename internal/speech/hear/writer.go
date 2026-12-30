package hear

import (
	"context"
	"sync"

	wire "github.com/popcan-app/contracts/speech"

	"github.com/popcan-app/popcan/internal/textcap"
)

type job struct {
	n     int
	id    int64
	pcm   []int16
	t     Transcriber
	early Phrase
}

func (j job) close() {
	if j.early != nil {
		j.early.Close()
	}
}

func (j job) write(ctx context.Context) (string, error) {
	if j.early != nil {
		defer j.early.Close()
		if text, err := j.early.End(ctx); err == nil || ctx.Err() != nil {
			return text, err
		}
	}
	return j.t.Transcribe(ctx, j.pcm)
}

// writer writes phrases down one after another and says one line for each. Those that were cancelled get no answer.
type writer struct {
	say func(id int64, text string, err error)

	ctx    context.Context
	cancel context.CancelFunc
	queue  chan job
	done   chan struct{}
	next   int

	mu      sync.Mutex
	dropped int
	current context.CancelFunc
}

func newWriter(ctx context.Context, say func(id int64, text string, err error)) *writer {
	ctx, cancel := context.WithCancel(ctx)
	w := &writer{say: say, ctx: ctx, cancel: cancel, queue: make(chan job, wire.MaxWaiting), done: make(chan struct{})}
	go w.work()
	return w
}

func (w *writer) Close() {
	w.cancel()
	<-w.done
	for {
		select {
		case j := <-w.queue:
			j.close()
		default:
			return
		}
	}
}

// add takes a phrase unless too many wait.
func (w *writer) add(j job) bool {
	w.next++
	j.n = w.next
	select {
	case w.queue <- j:
		return true
	default:
		j.close()
		return false
	}
}

func (w *writer) cancelAll() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.dropped = w.next
	if w.current != nil {
		w.current()
	}
}

func (w *writer) work() {
	defer close(w.done)
	for {
		select {
		case <-w.ctx.Done():
			return
		case j := <-w.queue:
			w.write(j)
		}
	}
}

func (w *writer) write(j job) {
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	w.mu.Lock()
	if j.n <= w.dropped {
		w.mu.Unlock()
		j.close()
		return
	}
	w.current = cancel
	w.mu.Unlock()
	text, err := j.write(ctx)
	w.mu.Lock()
	w.current = nil
	gone := j.n <= w.dropped
	w.mu.Unlock()
	if gone || w.ctx.Err() != nil {
		return
	}
	w.say(j.id, textcap.Line(text, wire.MaxText), err)
}
