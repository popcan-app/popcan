// Package serverlog keeps what Popcan logged about its own work, for the owner to read in the panel.
package serverlog

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	dirLogs  = "logs"
	fileNow  = "server.log"
	fileOld  = "server.1.log"
	maxFile  = 4 << 20
	maxText  = 1000
	maxLine  = 16 << 10
	maxRead  = 8 << 10
	maxLimit = 200
	server   = "server"

	Hidden = "[hidden]"
)

type LogLine struct {
	N     int64  `json:"n"`
	At    int64  `json:"at" doc:"Unix milliseconds"`
	Level string `json:"level" enum:"info,warn,error"`
	From  string `json:"from" doc:"The part of Popcan that wrote the line, or server"`
	Text  string `json:"text"`
}

type LogPage struct {
	Lines []LogLine `json:"lines"`
	Next  int64     `json:"next,omitempty" doc:"Pass it as before to go on; absent at the end"`
}

type Filter struct {
	Text string
	// Problems leaves warnings and errors.
	Problems bool
	// Before is the number of the last line that was read, 0 to start at the newest.
	Before int64
	Limit  int
}

type Log struct {
	dir string
	max int64

	mu   sync.Mutex
	f    *os.File
	size int64
	n    int64
	hide func(string) string
}

// Open goes on with the log in the data directory.
func Open(dataDir string) (*Log, error) {
	l := &Log{dir: filepath.Join(dataDir, dirLogs), max: maxFile}
	if err := os.MkdirAll(l.dir, 0o700); err != nil {
		return nil, err
	}
	for _, name := range []string{fileOld, fileNow} {
		if err := l.read(name, func(x LogLine) { l.n = max(l.n, x.N) }); err != nil {
			return nil, err
		}
	}
	return l, l.start()
}

func (l *Log) start() error {
	f, err := os.OpenFile(filepath.Join(l.dir, fileNow), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		return errors.Join(err, f.Close())
	}
	l.f, l.size = f, st.Size()
	return nil
}

func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}

// Forget empties the log.
func (l *Log) Forget() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil {
		_ = l.f.Close()
		l.f = nil
	}
	for _, name := range []string{fileOld, fileNow} {
		if err := os.Remove(filepath.Join(l.dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return l.start()
}

// SetHide takes values out of every later line that only the rest of Popcan knows to be secret.
func (l *Log) SetHide(f func(string) string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.hide = f
}

func (l *Log) add(at time.Time, level slog.Level, text string) {
	l.mu.Lock()
	hide := l.hide
	l.mu.Unlock()
	text = textcap.Line(text, maxRead)
	if hide != nil {
		text = hide(text)
	}
	from, text := parted(textcap.Line(redact(text), maxText))
	x := LogLine{At: at.UnixMilli(), Level: levelName(level), From: from, Text: text}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return
	}
	l.n++
	x.N = l.n
	b, err := json.Marshal(x)
	if err != nil {
		return
	}
	if l.size+int64(len(b))+1 > l.max {
		_ = l.f.Close()
		l.f = nil
		if os.Rename(filepath.Join(l.dir, fileNow), filepath.Join(l.dir, fileOld)) != nil || l.start() != nil {
			return
		}
	}
	n, _ := l.f.Write(append(b, '\n'))
	l.size += int64(n)
}

func levelName(l slog.Level) string {
	switch {
	case l >= slog.LevelError:
		return "error"
	case l >= slog.LevelWarn:
		return "warn"
	}
	return "info"
}

var part = regexp.MustCompile(`^([a-z][a-z0-9 -]{1,20}): (.+)$`)

func parted(text string) (from, rest string) {
	if m := part.FindStringSubmatch(text); m != nil {
		return m[1], m[2]
	}
	return server, text
}

// read calls take for every line of a file, oldest first. A line that is not whole is left out.
func (l *Log) read(name string, take func(LogLine)) error {
	f, err := os.Open(filepath.Join(l.dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 4096), maxLine)
	for sc.Scan() {
		var x LogLine
		if json.Unmarshal(sc.Bytes(), &x) == nil && x.N > 0 {
			take(x)
		}
	}
	if err := sc.Err(); !errors.Is(err, bufio.ErrTooLong) {
		return err
	}
	return nil
}

func (l *Log) each(ctx context.Context, take func(LogLine)) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, name := range []string{fileOld, fileNow} {
		if err := cmp.Or(ctx.Err(), l.read(name, take)); err != nil {
			return err
		}
	}
	return nil
}

// Page answers the newest lines that fit, newest first.
func (l *Log) Page(ctx context.Context, f Filter) (LogPage, error) {
	if f.Limit <= 0 || f.Limit > maxLimit {
		f.Limit = maxLimit
	}
	want := strings.ToLower(strings.TrimSpace(f.Text))
	kept := []LogLine{}
	more := false
	err := l.each(ctx, func(x LogLine) {
		if f.Before > 0 && x.N >= f.Before || f.Problems && x.Level == "info" || !strings.Contains(strings.ToLower(x.From+" "+x.Text), want) {
			return
		}
		if len(kept) == f.Limit {
			kept, more = slices.Delete(kept, 0, 1), true
		}
		kept = append(kept, x)
	})
	if err != nil {
		return LogPage{}, err
	}
	slices.Reverse(kept)
	p := LogPage{Lines: kept}
	if more {
		p.Next = kept[len(kept)-1].N
	}
	return p, nil
}

// Text is the whole log as a file, oldest line first.
func (l *Log) Text(ctx context.Context) ([]byte, error) {
	var b strings.Builder
	err := l.each(ctx, func(x LogLine) {
		b.WriteString(time.UnixMilli(x.At).UTC().Format(time.RFC3339))
		b.WriteString(" " + strings.ToUpper(x.Level) + " " + x.From + ": " + x.Text + "\n")
	})
	return []byte(b.String()), err
}

var (
	secretName = regexp.MustCompile(`(?i)(token|secret|passw|cookie|authorization|credential|recovery|private|api_?key)`)
	secrets    = []*regexp.Regexp{
		regexp.MustCompile(`\bpc[a-z]{0,3}_[A-Za-z0-9_-]{12,}`),
		regexp.MustCompile(`(?i)\bPCBK1[A-Z2-7 -]{20,}`),
		regexp.MustCompile(`(?i)\b(bearer|basic) +[A-Za-z0-9._~+/=-]{8,}`),
		regexp.MustCompile(`\beyJ[A-Za-z0-9._-]{16,}`),
		regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{12,}`),
	}
	named   = regexp.MustCompile(`(?i)\b([a-z0-9_-]*(?:token|secret|passw|cookie|credential|api_?key)[a-z0-9_-]*["']?\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s"',;&]+)`)
	address = regexp.MustCompile(`([a-z][a-z0-9+.-]*://)([^\s/?#"'@]*@)?([^\s?#"']*)([?#][^\s"']*)?`)
	opaque  = regexp.MustCompile(`[A-Za-z0-9+/_=-]{32,}`)
)

// redact takes out what looks like a secret: Popcan's own tokens and keys, those of others by their usual forms, names,
// passwords and queries in addresses, and long runs of mixed letters and digits.
func redact(s string) string {
	for _, re := range secrets {
		s = re.ReplaceAllString(s, Hidden)
	}
	s = address.ReplaceAllString(s, "$1$3")
	s = named.ReplaceAllString(s, "${1}"+Hidden)
	return opaque.ReplaceAllStringFunc(s, func(run string) string {
		if strings.ContainsAny(run, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") && strings.ContainsAny(run, "abcdefghijklmnopqrstuvwxyz") && strings.ContainsAny(run, "0123456789") {
			return Hidden
		}
		return run
	})
}

type handler struct {
	next  slog.Handler
	log   *Log
	group string
	attrs string
}

// Handler writes what goes to next into the log as well, from the level info on.
func (l *Log) Handler(next slog.Handler) slog.Handler { return &handler{next: next, log: l} }

func (h *handler) Enabled(ctx context.Context, level slog.Level) bool {
	return level >= slog.LevelInfo || h.next.Enabled(ctx, level)
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelInfo {
		var b strings.Builder
		b.WriteString(r.Message + h.attrs)
		r.Attrs(func(a slog.Attr) bool {
			write(&b, h.group, a)
			return true
		})
		h.log.add(r.Time, r.Level, b.String())
	}
	if !h.next.Enabled(ctx, r.Level) {
		return nil
	}
	return h.next.Handle(ctx, r)
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	var b strings.Builder
	for _, a := range attrs {
		write(&b, h.group, a)
	}
	n := *h
	n.next, n.attrs = h.next.WithAttrs(attrs), h.attrs+b.String()
	return &n
}

func (h *handler) WithGroup(name string) slog.Handler {
	n := *h
	n.next = h.next.WithGroup(name)
	if name != "" {
		n.group = h.group + name + "."
	}
	return &n
}

func write(b *strings.Builder, group string, a slog.Attr) {
	v := a.Value.Resolve()
	if v.Kind() == slog.KindGroup {
		if a.Key != "" {
			group += a.Key + "."
		}
		for _, x := range v.Group() {
			write(b, group, x)
		}
		return
	}
	if a.Key == "" {
		return
	}
	text := v.String()
	if secretName.MatchString(group + a.Key) {
		text = Hidden
	}
	b.WriteString(" " + group + a.Key + "=" + text)
}
