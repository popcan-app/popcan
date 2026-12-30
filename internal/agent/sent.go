package agent

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"
)

const (
	maxSentLog = 64
	tailRunes  = 40
)

// sentLog holds what Popcan answered an external agent's calls until its output names the call, to see whether the agent's
// program passed it on.
type sentLog struct {
	mu  sync.Mutex
	log []sentAnswer
}

type sentAnswer struct {
	name  string
	args  json.RawMessage
	bytes int
	tail  string
}

func (l *sentLog) add(name string, args json.RawMessage, text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.log) == maxSentLog {
		l.log = l.log[1:]
	}
	l.log = append(l.log, sentAnswer{name, slices.Clone(args), len(text), endOf(text)})
}

// lost says what is wrong when the program told less of an answer than Popcan gave it.
func (l *sentLog) lost(name string, args json.RawMessage, told string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	i := slices.IndexFunc(l.log, func(s sentAnswer) bool { return s.name == name && sameJSON(s.args, args) })
	if i < 0 {
		return ""
	}
	s := l.log[i]
	l.log = slices.Delete(l.log, i, i+1)
	switch {
	case s.tail == "" || strings.Contains(plainRunes(told), s.tail):
		return ""
	case strings.TrimSpace(told) == "":
		return fmt.Sprintf("Not delivered: Popcan answered %d bytes, and the agent's program passed none of them on.", s.bytes)
	}
	return fmt.Sprintf("Not delivered whole: Popcan answered %d bytes, and the agent's program passed on this instead:", s.bytes)
}

// plainRunes leaves out what programs write in their own way, such as spaces and escapes.
func plainRunes(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, s)
}

func endOf(s string) string {
	r := []rune(plainRunes(s[max(0, len(s)-1024):]))
	return string(r[max(0, len(r)-tailRunes):])
}
