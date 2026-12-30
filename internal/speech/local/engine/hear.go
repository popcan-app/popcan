package engine

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"

	"github.com/popcan-app/popcan/internal/ai"
)

const (
	maxSound   = 32 << 10
	maxAnswer  = 1 << 20
	maxBacklog = 40
)

// ask is how a recognition begins.
type ask struct {
	Language string   `json:"language,omitempty"`
	Among    []string `json:"among,omitempty"`
	Rate     int      `json:"rate,omitempty"`
	Partial  bool     `json:"partial,omitempty"`
}

type answer struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Language string `json:"language"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

func frame(w io.Writer, kind byte, b []byte) error {
	head := [5]byte{kind}
	binary.LittleEndian.PutUint32(head[1:], uint32(len(b)))
	_, err := w.Write(append(head[:], b...))
	return err
}

func pcmBytes(pcm []int16) []byte {
	b := make([]byte, 2*len(pcm))
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(b[2*i:], uint16(v))
	}
	return b
}

func sound(w io.Writer, pcm []int16) error {
	for b := pcmBytes(pcm); len(b) > 0; {
		n := min(len(b), maxSound)
		if err := frame(w, 'A', b[:n]); err != nil {
			return err
		}
		b = b[n:]
	}
	return nil
}

func read(r *bufio.Reader) (answer, error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return answer{}, err
	}
	n := binary.LittleEndian.Uint32(head[1:])
	if head[0] != 'J' || n > maxAnswer {
		return answer{}, ai.ErrAnswer
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return answer{}, err
	}
	var a answer
	if json.Unmarshal(b, &a) != nil {
		return answer{}, ai.ErrAnswer
	}
	return a, nil
}

func (a answer) err() error {
	return fmt.Errorf("%w: %s: %.200q", refused(a.Code), a.Code, a.Message)
}

// hear has a whole recording written down.
func (p *program) hear(ctx context.Context, q ask, pcm []int16) (answer, error) {
	start, err := json.Marshal(q)
	if err != nil {
		return answer{}, err
	}
	var out answer
	err = p.talk(ctx, hearSocket, func(c net.Conn) error {
		sent := make(chan struct{})
		defer func() { _ = c.Close(); <-sent }()
		go func() {
			defer close(sent)
			// What went wrong here is said or shown by the reader.
			if frame(c, 'S', start) == nil && sound(c, pcm) == nil {
				_ = frame(c, 'E', nil)
			}
		}()
		for r := bufio.NewReader(c); ; {
			a, err := read(r)
			switch {
			case err != nil:
				return hung(err)
			case a.Type == "error":
				return a.err()
			case a.Type == "done":
				out = a
				return nil
			}
		}
	})
	return out, err
}

// live is a recognition that runs while somebody speaks.
type live struct {
	cancel context.CancelFunc
	pcm    chan []int16
	done   chan struct{}
	once   sync.Once

	mu   sync.Mutex
	late bool
	text string
	err  error
}

var errLate = errors.New("speech: the program does not keep up")

// listen begins a recognition; partial gets the words so far, each time all of them.
func (p *program) listen(ctx context.Context, q ask, partial func(string)) (*live, error) {
	q.Partial = true
	start, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	l := &live{cancel: cancel, pcm: make(chan []int16, maxBacklog), done: make(chan struct{})}
	go func() {
		defer close(l.done)
		defer cancel()
		text, err := p.follow(ctx, start, l.pcm, partial)
		l.mu.Lock()
		l.text, l.err = text, err
		l.mu.Unlock()
	}()
	return l, nil
}

func (p *program) follow(ctx context.Context, start []byte, pcm <-chan []int16, partial func(string)) (text string, err error) {
	err = p.once(ctx, hearSocket, func(c net.Conn) error {
		sent := make(chan struct{})
		ended := make(chan struct{})
		defer func() { close(ended); _ = c.Close(); <-sent }()
		go func() {
			defer close(sent)
			if frame(c, 'S', start) != nil {
				return
			}
			for {
				select {
				case <-ended:
					return
				case b, more := <-pcm:
					if !more {
						_ = frame(c, 'E', nil)
						return
					}
					if sound(c, b) != nil {
						return
					}
				}
			}
		}()
		said := ""
		for r := bufio.NewReader(c); ; {
			a, err := read(r)
			switch {
			case err != nil:
				return hung(err)
			case a.Type == "error":
				return a.err()
			case a.Type == "phrase" && a.Text != "":
				if said != "" {
					said += " "
				}
				said += a.Text
				partial(said)
			case a.Type == "partial" && a.Text != "":
				if said != "" {
					a.Text = said + " " + a.Text
				}
				partial(a.Text)
			case a.Type == "done":
				text = a.Text
				return nil
			}
		}
	})
	return text, err
}

func (l *live) Audio(pcm []int16) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.late {
		return
	}
	select {
	case l.pcm <- pcm:
	default:
		l.late = true
	}
}

func (l *live) End(ctx context.Context) (string, error) {
	l.mu.Lock()
	late := l.late
	l.mu.Unlock()
	if late {
		l.Close()
		return "", errLate
	}
	l.once.Do(func() { close(l.pcm) })
	select {
	case <-l.done:
	case <-ctx.Done():
		l.Close()
		return "", ctx.Err()
	}
	return l.text, l.err
}

func (l *live) Close() {
	l.cancel()
	<-l.done
}
