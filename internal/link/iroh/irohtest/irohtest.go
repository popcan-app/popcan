package irohtest

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	holdFor = 2 * time.Second
	maxLine = 1024
)

type Relay struct {
	ln     net.Listener
	dials  atomic.Int64
	served atomic.Int64

	mu      sync.Mutex
	waiting map[string]chan *end
	open    map[net.Conn]struct{}
	closed  bool
}

type end struct {
	net.Conn
	r    *bufio.Reader
	from string
	done chan struct{}
}

func NewRelay() (*Relay, error) {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	r := &Relay{ln: ln, waiting: map[string]chan *end{}, open: map[net.Conn]struct{}{}}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go r.serve(c)
		}
	}()
	return r, nil
}

func (r *Relay) URL() string { return "https://" + r.ln.Addr().String() + "/" }

func (r *Relay) Dials() int { return int(r.dials.Load()) }

func (r *Relay) Connections() int { return int(r.served.Load()) }

func (r *Relay) Close() {
	_ = r.ln.Close()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	for c := range r.open {
		_ = c.Close()
	}
}

func (r *Relay) queue(key string) chan *end {
	r.mu.Lock()
	defer r.mu.Unlock()
	q := r.waiting[key]
	if q == nil {
		q = make(chan *end)
		r.waiting[key] = q
	}
	return q
}

func (r *Relay) track(c net.Conn) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return false
	}
	r.open[c] = struct{}{}
	return true
}

func (r *Relay) serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	if !r.track(c) {
		return
	}
	defer func() {
		r.mu.Lock()
		delete(r.open, c)
		r.mu.Unlock()
	}()
	r.served.Add(1)
	br := bufio.NewReaderSize(c, maxLine)
	line, err := br.ReadSlice('\n')
	if err != nil {
		return
	}
	w := strings.Fields(string(line))
	switch {
	case len(w) == 3 && w[0] == "WAIT":
		r.wait(c, br, w[1]+" "+w[2])
	case len(w) == 4 && w[0] == "DIAL":
		r.dials.Add(1)
		e := &end{Conn: c, r: br, from: w[1], done: make(chan struct{})}
		select {
		case r.queue(w[2] + " " + w[3]) <- e:
			<-e.done
		case <-time.After(holdFor):
			_, _ = fmt.Fprintln(c, "NO")
		}
	}
}

func (r *Relay) wait(c net.Conn, br *bufio.Reader, key string) {
	gone := make(chan struct{})
	go func() { _, _ = br.Peek(1); close(gone) }()
	select {
	case peer := <-r.queue(key):
		defer close(peer.done)
		if _, err := fmt.Fprintln(peer, "OK"); err != nil {
			return
		}
		if _, err := fmt.Fprintln(c, "GO "+peer.from); err != nil {
			return
		}
		up := make(chan struct{})
		go func() { defer close(up); pipe(c, peer.r) }()
		<-gone
		pipe(peer.Conn, br)
		<-up
	case <-gone:
	}
}

func pipe(dst net.Conn, src io.Reader) {
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
	}
	if c, ok := dst.(interface{ CloseWrite() error }); ok {
		_ = c.CloseWrite()
	}
}

func Helper() (code int, ran bool) {
	if len(os.Args) > 1 && os.Args[1] == "--key" {
		return run(os.Args[1:]), true
	}
	return 0, false
}

type helper struct {
	id, relay string

	mu      sync.Mutex
	allowed []string
}

func run(args []string) int {
	flags := map[string]string{}
	for i := 0; i+1 < len(args); i += 2 {
		flags[args[i]] = args[i+1]
	}
	raw, err := os.ReadFile(flags["--key"])
	seed, e := hex.DecodeString(strings.TrimSuffix(string(raw), "\n"))
	if err != nil || e != nil || len(seed) != ed25519.SeedSize {
		return 2
	}
	_ = os.Remove(flags["--socket"])
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", flags["--socket"])
	if err != nil {
		return 1
	}
	h := &helper{id: hex.EncodeToString(ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)), relay: flags["--relay"]}
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go h.serve(c.(*net.UnixConn))
		}
	}()
	<-term
	_ = ln.Close()
	return 0
}

func list(words []string) string {
	q := make([]string, len(words))
	for i, w := range words {
		q[i] = fmt.Sprintf("%q", w)
	}
	return "[" + strings.Join(q, ",") + "]"
}

func head(alpn, remote string) string {
	return fmt.Sprintf(`{"alpn":%q,"remote":%q,"v":3}`+"\n", alpn, remote)
}

func (h *helper) serve(c *net.UnixConn) {
	defer func() { _ = c.Close() }()
	br := bufio.NewReaderSize(c, maxLine)
	line, err := br.ReadSlice('\n')
	if err != nil {
		return
	}
	w := strings.Fields(string(line))
	if len(w) == 0 {
		return
	}
	switch {
	case w[0] == "STATUS":
		_, _ = fmt.Fprintf(c, `{"addrs":[],"id":%q,"relay":%q,"v":3}`+"\n", h.id, h.relay)
	case w[0] == "ALLOW":
		h.mu.Lock()
		h.allowed = w[1:]
		h.mu.Unlock()
		_, _ = fmt.Fprintf(c, `{"alpns":%s,"v":3}`+"\n", list(w[1:]))
	case w[0] == "ACCEPT" && len(w) == 2:
		h.mu.Lock()
		ok := slices.ContainsFunc(h.allowed, func(a string) bool { return a == w[1] || strings.HasPrefix(a, w[1]+"=") })
		h.mu.Unlock()
		if !ok {
			_, _ = fmt.Fprintln(c, `{"error":"alpn"}`)
			return
		}
		h.stream(c, br, h.relay, "WAIT "+h.id+" "+w[1], func(answer string) string {
			from, ok := strings.CutPrefix(answer, "GO ")
			if !ok {
				return ""
			}
			return head(w[1], from)
		})
	case w[0] == "DIAL" && len(w) >= 3:
		relay := h.relay
		if len(w) > 3 && strings.HasPrefix(w[3], "http") {
			relay = w[3]
		}
		h.stream(c, br, relay, "DIAL "+h.id+" "+w[1]+" "+w[2], func(answer string) string {
			if answer != "OK" {
				return ""
			}
			return head(w[2], w[1])
		})
	}
}

func (h *helper) stream(c *net.UnixConn, br *bufio.Reader, relay, request string, header func(string) string) {
	refuse := func() { _, _ = fmt.Fprintln(c, `{"error":"dial"}`) }
	u, err := url.Parse(relay)
	if err != nil {
		refuse()
		return
	}
	far, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", u.Host)
	if err != nil {
		refuse()
		return
	}
	defer func() { _ = far.Close() }()
	if _, err := fmt.Fprintln(far, request); err != nil {
		refuse()
		return
	}
	gone := make(chan error, 1)
	go func() {
		_, err := br.Peek(1)
		if err != nil {
			_ = far.Close()
		}
		gone <- err
	}()
	fr := bufio.NewReaderSize(far, maxLine)
	line, err := fr.ReadString('\n')
	if err != nil {
		refuse()
		return
	}
	first := header(strings.TrimSpace(line))
	if first == "" {
		refuse()
		return
	}
	if _, err := io.WriteString(c, first); err != nil {
		return
	}
	down := make(chan struct{})
	go func() { defer close(down); pipe(c, fr) }()
	if <-gone == nil {
		pipe(far, br)
	}
	<-down
}
