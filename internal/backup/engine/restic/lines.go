package restic

import (
	"bytes"
	"encoding/json"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

const (
	longest = 1 << 20
	most    = 100
	wordy   = 4 << 10
	plain   = "plain"
)

// lines hands on whole lines and leaves out those that are too long.
type lines struct {
	take func(string)
	b    []byte
	skip bool
}

func (l *lines) Write(b []byte) (int, error) {
	n := len(b)
	for {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			l.add(b)
			return n, nil
		}
		l.add(b[:i])
		l.end()
		b = b[i+1:]
	}
}

func (l *lines) add(b []byte) {
	if l.skip = l.skip || len(l.b)+len(b) > longest; l.skip {
		l.b = nil
		return
	}
	l.b = append(l.b, b...)
}

func (l *lines) end() {
	if s := strings.TrimSpace(string(l.b)); !l.skip && s != "" {
		l.take(s)
	}
	l.b, l.skip = l.b[:0], false
}

// message is a line of JSON; Text is what an error says, in all three forms the program has for it.
type message struct {
	Type   string
	Text   string
	During string
	Item   string

	engine.Progress
	Snapshot string
	Added    int64
	Start    time.Time
}

type wire struct {
	Type    string `json:"message_type"`
	Message string `json:"message"`
	Error   struct {
		Message string `json:"message"`
	} `json:"error"`
	During string `json:"during"`
	Item   string `json:"item"`

	TotalFiles    uint64 `json:"total_files"`
	FilesDone     uint64 `json:"files_done"`
	FilesRestored uint64 `json:"files_restored"`
	FilesSkipped  uint64 `json:"files_skipped"`
	TotalBytes    uint64 `json:"total_bytes"`
	BytesDone     uint64 `json:"bytes_done"`
	BytesRestored uint64 `json:"bytes_restored"`
	BytesSkipped  uint64 `json:"bytes_skipped"`

	Snapshot string    `json:"snapshot_id"`
	Start    time.Time `json:"backup_start"`
	summary
}

type summary struct {
	Files uint64 `json:"total_files_processed"`
	Size  uint64 `json:"total_bytes_processed"`
	Added uint64 `json:"data_added_packed"`
}

func number(n ...uint64) int64 {
	sum := uint64(0)
	for _, x := range n {
		if x > math.MaxInt64-sum {
			return math.MaxInt64
		}
		sum += x
	}
	return int64(sum)
}

// read answers false for the plain lines the program writes between those of JSON.
func read(line string) (message, bool) {
	var w wire
	if !strings.HasPrefix(line, "{") || json.Unmarshal([]byte(line), &w) != nil || w.Type == "" {
		return message{}, false
	}
	m := message{
		Type: w.Type, Text: w.Message + w.Error.Message, During: w.During, Item: w.Item,
		Snapshot: w.Snapshot, Added: number(w.Added), Start: w.Start,
		Files: number(w.FilesDone, w.FilesRestored, w.FilesSkipped), TotalFiles: number(w.TotalFiles),
		Bytes: number(w.BytesDone, w.BytesRestored, w.BytesSkipped), TotalBytes: number(w.TotalBytes),
	}
	if w.Type == "summary" && w.Snapshot != "" {
		m.Progress = engine.Progress{Files: number(w.Files), TotalFiles: number(w.Files), Bytes: number(w.Size), TotalBytes: number(w.Size)}
	}
	return m, true
}

// heard follows a run: what it said about its errors, and whether it still gets on.
type heard struct {
	said   func(message)
	reads  bool
	limit  time.Duration
	timer  *time.Timer
	last   string
	far    engine.Progress
	ends   []string
	faults []string
	// answered is a run whose answer has begun, so that it cannot be repeated.
	answered bool
}

func (h *heard) alive() { h.timer.Reset(h.limit) }

var clock = regexp.MustCompile(`^\[[0-9:]+\]\s*`)

// line counts as a sign of life only when it says something new: the program repeats itself while it waits.
func (h *heard) line(s string) {
	m, ok := read(s)
	switch {
	case !ok:
		if s = clock.ReplaceAllString(s, ""); s != h.last {
			h.last = s
			h.alive()
		}
		return
	case m.Type == "status":
		if m.Progress != h.far {
			h.far = m.Progress
			h.alive()
		}
	default:
		if h.reads && m.Type == "summary" {
			h.limit *= 6
		}
		h.alive()
	}
	if h.said != nil {
		h.said(m)
	}
}

// fault hands on errors only: a dump writes to the same stream and could make up a summary.
func (h *heard) fault(s string) {
	m, ok := read(s)
	if ok {
		s = m.Text
	} else {
		m = message{Type: plain, Text: s}
	}
	if h.said != nil && (m.Type == plain || m.Type == "error" || m.Type == "exit_error") {
		h.said(m)
	}
	s = s[:min(len(s), wordy)]
	if m.Type == "exit_error" || strings.HasPrefix(s, "Fatal: ") {
		h.ends = append(h.ends, s)
	} else {
		h.faults = append(h.faults, s)
	}
	for _, list := range []*[]string{&h.ends, &h.faults} {
		if n := len(*list) - most; n > 0 {
			*list = append((*list)[:0], (*list)[n:]...)
		}
	}
}
