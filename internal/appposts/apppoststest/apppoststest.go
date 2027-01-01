// Package apppoststest checks a taker of posts and has one in memory for whoever hands posts over.
package apppoststest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/msgscan"
)

// Taker remembers what it took. Err is what it answers instead, and Apps are those there are, all while it is empty.
type Taker struct {
	Apps []string

	mu    sync.Mutex
	err   error
	posts []appposts.Post
}

func (t *Taker) Fail(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.err = err
}

func (t *Taker) Posts() []appposts.Post {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.posts)
}

func (t *Taker) Take(ctx context.Context, p appposts.Post) error {
	if err := p.Check(); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return appposts.ErrUnavailable
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case t.err != nil:
		return t.err
	case len(t.Apps) > 0 && !slices.Contains(t.Apps, p.App):
		return appposts.ErrNoApp
	}
	p.To, p.Links = slices.Clone(p.To), slices.Clone(p.Links)
	t.posts = append(t.posts, p)
	return nil
}

// Run is what every taker keeps to. made answers one that has app and not the app "gone".
func Run(t *testing.T, app string, made func(t *testing.T) appposts.Taker) {
	t.Helper()
	message := appposts.Post{App: app, Kind: appposts.Message, Title: "Backup failed", Text: "The disk is full"}
	mail := appposts.Post{App: app, Kind: appposts.Mail, To: []string{appposts.OwnerMail, "martin@example.com"}, Title: "Reset", Links: []msgscan.Anchor{{URL: "https://app.example.com/reset"}}}
	with := func(p appposts.Post, f func(*appposts.Post)) appposts.Post {
		f(&p)
		return p
	}
	for name, c := range map[string]struct {
		post appposts.Post
		want error
	}{
		"a message":                      {message, nil},
		"a mail to a stranger too":       {mail, nil},
		"an app that is not there":       {with(message, func(p *appposts.Post) { p.App = "gone" }), appposts.ErrNoApp},
		"a mail for nobody":              {with(mail, func(p *appposts.Post) { p.To = nil }), appposts.ErrInvalid},
		"a message for somebody":         {with(message, func(p *appposts.Post) { p.To = []string{appposts.OwnerMail} }), appposts.ErrInvalid},
		"a text that is too long":        {with(message, func(p *appposts.Post) { p.Text = strings.Repeat("a", appposts.MaxText+1) }), appposts.ErrInvalid},
		"a recipient that is no address": {with(mail, func(p *appposts.Post) { p.To = []string{"Ben <ben@example.com>"} }), appposts.ErrInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			if err := made(t).Take(t.Context(), c.post); !errors.Is(err, c.want) {
				t.Errorf("%v, want %v", err, c.want)
			}
		})
	}
	t.Run("a request that ended", func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if err := made(t).Take(ctx, message); err == nil {
			t.Error("a post counts as kept though nobody waited for it")
		}
	})
}
