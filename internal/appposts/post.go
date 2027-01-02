// Package appposts is what apps on the server write to people: messages and mail.
package appposts

import (
	"context"
	"errors"
	"net/mail"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/msgscan"
)

var (
	ErrNotFound    = errors.New("appposts: not found")
	ErrInvalid     = errors.New("appposts: invalid")
	ErrNoApp       = errors.New("appposts: no such app")
	ErrFull        = errors.New("appposts: the disk is nearly full")
	ErrUnavailable = errors.New("appposts: not kept")
	ErrNothing     = errors.New("appposts: the app sends nothing Popcan can set up")
	ErrElsewhere   = errors.New("appposts: the app is on another machine")
	ErrBusy        = errors.New("appposts: the app is being worked on")
	ErrDiskAway    = errors.New("appposts: the disk of the app is not connected")
	ErrNoData      = errors.New("appposts: the data of the app is missing")
	ErrNotBuilt    = errors.New("appposts: not built")
)

type Kind string

const (
	Message Kind = "message"
	Mail    Kind = "mail"
)

const (
	MaxTitle      = 500
	MaxText       = 64 << 10
	MaxLinks      = msgscan.MaxLinks
	MaxLink       = 2048
	MaxRecipients = 50
)

// OwnerMail is the address of the owner in every app.
const OwnerMail = "owner@popcan.internal"

// What a pack writes as an address of Apprise, where an app never says what is important.
const (
	MarkMessage   = "popcan://message"
	MarkImportant = "popcan://important"
)

// Post is one message or one mail, read and cleaned by whoever took it.
type Post struct {
	// App is known from the socket it came through, never from what it says.
	App  string
	Kind Kind
	// To are the recipients of the envelope of a mail. A message has none.
	To          []string
	Title, Text string
	// Links are the addresses in it in their order, the one from a field of a message first.
	Links     []msgscan.Anchor
	Important bool
}

// Taker keeps what apps write. Nil means that it is on the disk, or that the owner's choice or a limit left it out. An app
// hears of no error but ErrFull and ErrUnavailable, after which it may try again.
type Taker interface {
	Take(ctx context.Context, p Post) error
}

// Check is ErrInvalid for a post no taker may hand on.
func (p Post) Check() error {
	text := func(s string, most int) bool {
		return len(s) <= most && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
	}
	link := func(l msgscan.Anchor) bool { return l.URL != "" && text(l.URL, MaxLink) && text(l.Text, MaxText) }
	address := func(s string) bool {
		a, err := mail.ParseAddress(s)
		return err == nil && a.Name == "" && a.Address == s
	}
	good := p.App != "" && text(p.Title, MaxTitle) && text(p.Text, MaxText) && len(p.Links) <= MaxLinks &&
		!slices.ContainsFunc(p.Links, func(l msgscan.Anchor) bool { return !link(l) })
	switch p.Kind {
	case Message:
		good = good && len(p.To) == 0 && p.Title+p.Text != ""
	case Mail:
		good = good && len(p.To) > 0 && len(p.To) <= MaxRecipients && !slices.ContainsFunc(p.To, func(s string) bool { return !address(s) })
	default:
		good = false
	}
	if !good {
		return ErrInvalid
	}
	return nil
}
