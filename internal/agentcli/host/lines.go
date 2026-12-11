package host

import (
	"bytes"
	"errors"
)

const (
	MaxLine   = 16 << 20
	MaxOutput = 1 << 30
)

var errOutput = errors.New("external agent: too much output")

// lines splits an agent's output. A line over the cap is dropped; output over the total ends the run.
type lines struct {
	max, total int
	each       func([]byte)
	buf        []byte
	skip       bool
	seen       int
}

func (l *lines) Write(p []byte) (int, error) {
	n := len(p)
	if l.seen += n; l.seen > l.total {
		return 0, errOutput
	}
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		part := p
		if i >= 0 {
			part, p = p[:i], p[i+1:]
		} else {
			p = nil
		}
		if !l.skip && len(l.buf)+len(part) > l.max {
			l.skip, l.buf = true, nil
		}
		if !l.skip {
			l.buf = append(l.buf, part...)
		}
		if i < 0 {
			continue
		}
		if !l.skip && len(bytes.TrimSpace(l.buf)) > 0 {
			l.each(l.buf)
		}
		l.buf, l.skip = l.buf[:0], false
	}
	return n, nil
}
