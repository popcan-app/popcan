package appmail

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"

	gosmtp "github.com/emersion/go-smtp"

	"github.com/popcan-app/popcan/internal/appposts"
)

// held counts the mail of each app that is being read.
type held struct {
	mu  sync.Mutex
	app map[string]int
}

func (h *held) add(app string, n int) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if n > 0 && h.app[app]+n > maxHeld {
		return false
	}
	if h.app == nil {
		h.app = map[string]int{}
	}
	if h.app[app] += n; h.app[app] == 0 {
		delete(h.app, app)
	}
	return true
}

type raw struct {
	bytes.Buffer
	held *held
	app  string
}

func (r *raw) Write(b []byte) (int, error) {
	if !r.held.add(r.app, len(b)) {
		return 0, errBusy
	}
	return r.Buffer.Write(b)
}

func (r *raw) free() { r.held.add(r.app, -r.Len()) }

// Data answers nil, which the app hears as 250, only for a mail that came whole and is kept.
func (c *session) Data(r io.Reader) error {
	to := c.recipients()
	b := &raw{held: &c.s.held, app: c.app}
	defer b.free()
	// The writer alone: a buffer that reads by itself would count nothing.
	_, err := io.Copy(struct{ io.Writer }{b}, r)
	switch {
	case errors.Is(err, errBusy), errors.Is(err, gosmtp.ErrDataTooLarge):
		return err
	case err != nil:
		return errPart
	}
	p, err := read(c.app, to, b.Bytes())
	if err != nil {
		return errMail
	}
	ctx, stop := context.WithTimeout(c.s.ctx, keepTime)
	defer stop()
	switch err := c.s.to.Take(ctx, p); {
	case err == nil:
		return nil
	case errors.Is(err, appposts.ErrFull):
		return errFull
	default:
		c.s.log.Warn("a mail of a server app was not kept", "app", c.app, "err", err)
		return errKept
	}
}
