// Package enginetest is the program of local speech without its models: it speaks both protocols and answers what a test says.
package enginetest

import (
	"bufio"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/popcan-app/popcan/internal/speech/local"
)

// Heard is a recognition the program was asked for.
type Heard struct {
	Language string   `json:"language"`
	Among    []string `json:"among"`
	Rate     int      `json:"rate"`
	Partial  bool     `json:"partial"`
	Samples  int      `json:"-"`
}

// Spoken is a text the program was asked to speak.
type Spoken struct {
	Text   string   `json:"text"`
	Voice  string   `json:"voice"`
	Prefer []string `json:"prefer"`
}

// Containers stands for the container engine: a container is a pair of sockets.
type Containers struct {
	mu sync.Mutex
	// Images are those that are here, with the list each carries.
	Images map[string][]byte
	// Remote are those that can be downloaded.
	Remote map[string][]byte
	// Browsers has what an image carries for a browser.
	Browsers map[string]map[string][]byte
	running  map[string]*box

	// Text is what is heard, Rate the rate of the voice.
	Text string
	Rate int
	// Refuse is a code either program answers with. Drop is how many connections close without an answer.
	Refuse string
	Drop   int
	// Bad is an image that does not work, Dead an engine that does not answer.
	Bad  string
	Dead bool

	starts  []string
	runs    []local.Run
	heard   []Heard
	spoken  []Spoken
	removed []string
}

type box struct {
	image string
	ls    []net.Listener
}

var (
	errMissing = errors.New("speech: no such image")
	errDead    = errors.New("speech: no engine")
)

func (c *Containers) Image(_ context.Context, image string) (local.Program, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Dead {
		return local.Program{}, errDead
	}
	_, ok := c.Images[image]
	return local.Program{Here: ok, Bytes: 1000}, nil
}

func (c *Containers) Fetch(_ context.Context, image string, said func(done, total int64)) error {
	c.mu.Lock()
	b, ok := c.Remote[image]
	c.mu.Unlock()
	if !ok {
		return local.ErrNetwork
	}
	said(100, 100)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Images == nil {
		c.Images = map[string][]byte{}
	}
	c.Images[image] = b
	return nil
}

func (c *Containers) List(_ context.Context, image string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.Images[image]
	if !ok {
		return nil, errMissing
	}
	return b, nil
}

func (c *Containers) Browser(_ context.Context, image, dir string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.Browsers[image]) == 0 {
		return local.ErrNoBrowser
	}
	for name, b := range c.Browsers[image] {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func (c *Containers) RemoveImage(_ context.Context, image string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.Images, image)
	c.removed = append(c.removed, image)
	return nil
}

func (c *Containers) Start(ctx context.Context, role string, r local.Run) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.Images[r.Image]; !ok {
		return errMissing
	}
	if b := c.running[role]; b != nil && b.image == r.Image {
		return nil
	}
	b := &box{image: r.Image}
	var lc net.ListenConfig
	for name, serve := range map[string]func(net.Conn, string){"recognize.sock": c.hear, "speak.sock": c.speak} {
		at := filepath.Join(r.Sockets, name)
		_ = os.Remove(at)
		l, err := lc.Listen(ctx, "unix", at)
		if err != nil {
			return err
		}
		b.ls = append(b.ls, l)
		go func() {
			for {
				conn, err := l.Accept()
				if err != nil {
					return
				}
				go func() {
					defer func() { _ = conn.Close() }()
					serve(conn, r.Image)
				}()
			}
		}()
	}
	if c.running == nil {
		c.running = map[string]*box{}
	}
	c.running[role] = b
	c.starts = append(c.starts, role)
	c.runs = append(c.runs, r)
	return nil
}

func (c *Containers) Stop(_ context.Context, role string) error {
	c.Rest(role)
	return nil
}

// Rest ends a container as the program does when nobody needs it.
func (c *Containers) Rest(role string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if b := c.running[role]; b != nil {
		for _, l := range b.ls {
			_ = l.Close()
		}
	}
	delete(c.running, role)
}

// Said is what the program wrote to its log.
func (c *Containers) Said(context.Context, string) []string { return []string{"a line of the log"} }

// Set changes what the program does while it runs.
func (c *Containers) Set(change func(*Containers)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	change(c)
}

func (c *Containers) Starts() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.starts)
}

func (c *Containers) Runs() []local.Run {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.runs)
}

func (c *Containers) Heard() []Heard {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.heard)
}

func (c *Containers) Spoken() []Spoken {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.spoken)
}

func (c *Containers) Removed() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.removed)
}

// turn says whether this connection closes without an answer, which code it answers with, and what it says.
func (c *Containers) turn(image string) (drop bool, refuse, text string, rate int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Drop > 0 {
		c.Drop--
		return true, "", "", 0
	}
	refuse = c.Refuse
	if image == c.Bad {
		refuse = "internal"
	}
	return false, refuse, c.Text, cmp.Or(c.Rate, 22050)
}

func message(w io.Writer, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	head := make([]byte, 5, 5+len(b))
	head[0] = 'J'
	binary.LittleEndian.PutUint32(head[1:], uint32(len(b)))
	_, _ = w.Write(append(head, b...))
}

func (c *Containers) hear(conn net.Conn, image string) {
	r := bufio.NewReader(conn)
	var h Heard
	begun := false
	for {
		var head [5]byte
		if _, err := io.ReadFull(r, head[:]); err != nil {
			return
		}
		b := make([]byte, binary.LittleEndian.Uint32(head[1:]))
		if _, err := io.ReadFull(r, b); err != nil {
			return
		}
		if !begun {
			drop, refuse, _, _ := c.turn(image)
			if drop {
				return
			}
			if refuse != "" || head[0] != 'S' || json.Unmarshal(b, &h) != nil {
				message(conn, map[string]string{"type": "error", "code": cmp.Or(refuse, "input"), "message": "no"})
				return
			}
			begun = true
			message(conn, map[string]string{"type": "ready"})
			continue
		}
		c.mu.Lock()
		text := c.Text
		c.mu.Unlock()
		switch head[0] {
		case 'A':
			h.Samples += len(b) / 2
			if h.Partial {
				message(conn, map[string]string{"type": "partial", "text": text[:len(text)/2]})
			}
		case 'E':
			c.mu.Lock()
			c.heard = append(c.heard, h)
			c.mu.Unlock()
			if text != "" {
				message(conn, map[string]string{"type": "phrase", "text": text})
			}
			message(conn, map[string]string{"type": "done", "text": text, "language": h.Language})
			h, begun = Heard{}, false
		}
	}
}

func (c *Containers) speak(conn net.Conn, image string) {
	b, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return
	}
	drop, refuse, _, rate := c.turn(image)
	if drop {
		return
	}
	var q Spoken
	if json.Unmarshal(b, &q) != nil {
		refuse = "request"
	}
	line := func(v any) {
		if b, err := json.Marshal(v); err == nil {
			_, _ = conn.Write(append(b, '\n'))
		}
	}
	if refuse != "" {
		line(map[string]string{"error": refuse, "message": "no"})
		return
	}
	c.mu.Lock()
	c.spoken = append(c.spoken, q)
	c.mu.Unlock()
	line(map[string]any{"language": "en", "voice": q.Voice, "rate": rate})
	for range 2 {
		piece := make([]byte, 4+rate)
		binary.LittleEndian.PutUint32(piece, uint32(rate))
		for i := 4; i < len(piece); i += 2 {
			binary.LittleEndian.PutUint16(piece[i:], uint16(8000*(i/2%2)))
		}
		if _, err := conn.Write(piece); err != nil {
			return
		}
	}
	_, _ = conn.Write(make([]byte, 4))
	line(struct{}{})
}
