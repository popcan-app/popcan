package telephony

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
)

var (
	ErrAuth        = errors.New("telephony: credentials rejected")
	ErrConnect     = errors.New("telephony: provider unreachable")
	ErrProvider    = errors.New("telephony: provider error")
	ErrRejected    = errors.New("telephony: message rejected")
	ErrUnsupported = errors.New("telephony: not supported by this provider")
	ErrSignature   = errors.New("telephony: bad webhook signature")
	ErrMalformed   = errors.New("telephony: malformed webhook")
	ErrInvalid     = errors.New("telephony: invalid input")
	ErrPartial     = errors.New("telephony: only part of the message was sent")
	// ErrUnsure is an ErrConnect after the request may have reached the provider.
	ErrUnsure = fmt.Errorf("%w before it answered", ErrConnect)
)

type Capability string

const (
	CapSMS   Capability = "sms"
	CapVoice Capability = "voice"
)

type Direction string

const (
	In  Direction = "in"
	Out Direction = "out"
)

type Credentials struct {
	Account string
	Secret  string
	Key     string
	// Host is the address of a provider that stands in the owner's home, and Key then the certificate it is known by.
	Host string
	// Plain reads the pages of such a provider without TLS; only the first contact decides that.
	Plain bool
}

type Number struct {
	Number   string
	RemoteID string
	Caps     []Capability
}

type Message struct {
	RemoteID  string
	From      string
	To        string
	Text      string
	At        time.Time
	Direction Direction
	Cost      Money
	// Parts are the SMS of one sent text in their order, empty when it was one or nobody knows. Send answers them with
	// an error too.
	Parts []PartState
}

// PartState is what became of one SMS of a longer text.
type PartState string

const (
	PartSent   PartState = "sent"
	PartUnsure PartState = "unsure"
	PartStayed PartState = "stayed"
)

type Money struct {
	Micros   int64
	Currency string
}

func (m Money) Abs() Money {
	if m.Micros < 0 {
		m.Micros = -m.Micros
	}
	return m
}

type Balance struct {
	Balance    Money
	MonthSpend Money
	HasSpend   bool
}

type CallStatus string

const (
	CallRinging   CallStatus = "ringing"
	CallAnswered  CallStatus = "answered"
	CallCompleted CallStatus = "completed"
	CallMissed    CallStatus = "missed"
	CallBusy      CallStatus = "busy"
	CallFailed    CallStatus = "failed"
)

type Call struct {
	RemoteID  string
	From      string
	To        string
	At        time.Time
	Duration  time.Duration
	Direction Direction
	Status    CallStatus
}

type Event struct {
	Message *Message
	Call    *Call
}

type Request struct {
	Method string
	URL    string
	Header http.Header
	Body   []byte
}

type Reply struct {
	Status      int
	ContentType string
	Body        []byte
}

type Provider interface {
	Kind() string
	Numbers(ctx context.Context, cred Credentials) ([]Number, error)
	Send(ctx context.Context, cred Credentials, from, to, text string) (Message, error)
	Webhook(ctx context.Context, cred Credentials, req Request, now time.Time) ([]Event, Reply, error)
}

type Poller interface {
	Poll(ctx context.Context, cred Credentials, number string, since time.Time) ([]Message, error)
}

// Splitter is a provider that sends a longer text as several SMS. Pieces is how many, 0 for a text it does not take.
type Splitter interface {
	Pieces(text string) int
}

type personKey struct{}

// WithPerson marks a send the owner makes by hand and waits for, so that a provider may ask for a press.
func WithPerson(ctx context.Context) context.Context {
	return context.WithValue(ctx, personKey{}, true)
}

// WithoutPerson takes the mark back when the owner is gone.
func WithoutPerson(ctx context.Context) context.Context {
	return context.WithValue(ctx, personKey{}, nil)
}

func PersonWaits(ctx context.Context) bool { return ctx.Value(personKey{}) != nil }

type CallLister interface {
	Calls(ctx context.Context, cred Credentials, since, now time.Time) ([]Call, error)
}

type Releaser interface {
	Release(ctx context.Context, cred Credentials, n Number) error
}

type PriceLookup interface {
	Price(ctx context.Context, cred Credentials, remoteID string) (Money, bool, error)
}

type Accountant interface {
	Balance(ctx context.Context, cred Credentials, now time.Time) (Balance, error)
}

const (
	MaxText = 1600
	// Relisted is how long a deleted message or call may still be listed by its provider.
	Relisted  = 30 * 24 * time.Hour
	MaxEvents = 50
	MaxCalls  = 500
	maxMoney  = 1_000_000_000_000_000
)

func ParseMoney(s, currency string) (Money, bool) {
	s = strings.TrimSpace(s)
	neg := strings.HasPrefix(s, "-")
	if neg || strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	if s == "" || len(s) > 32 {
		return Money{}, false
	}
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	var micros int64
	for _, r := range whole {
		if r < '0' || r > '9' {
			return Money{}, false
		}
		micros = micros*10 + int64(r-'0')
		if micros > maxMoney/1_000_000 {
			return Money{}, false
		}
	}
	micros *= 1_000_000
	scale := int64(100_000)
	for _, r := range frac {
		if r < '0' || r > '9' {
			return Money{}, false
		}
		micros += int64(r-'0') * scale
		scale /= 10
	}
	if neg {
		micros = -micros
	}
	return Money{Micros: micros, Currency: Currency(currency)}, true
}

func Currency(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) != 3 {
		return ""
	}
	for _, r := range s {
		if r < 'A' || r > 'Z' {
			return ""
		}
	}
	return s
}

func Normalize(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 64 {
		return ""
	}
	digits := make([]rune, 0, len(s))
	letters := false
	for i, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits = append(digits, r)
		case r == '+' && i == 0:
		case r == ' ' || r == '-' || r == '(' || r == ')' || r == '.':
		case unicode.IsLetter(r):
			letters = true
		case unicode.IsPrint(r):
			letters = true
		}
	}
	if letters {
		var b strings.Builder
		for _, r := range s {
			if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '-' || r == '.' || r == '&' {
				b.WriteRune(r)
			}
			if b.Len() >= 32 {
				break
			}
		}
		return strings.TrimSpace(b.String())
	}
	if len(digits) < 3 || len(digits) > 15 {
		return ""
	}
	if len(digits) <= 6 {
		return string(digits)
	}
	return "+" + string(digits)
}

func SortCalls(calls []Call) []Call {
	slices.SortStableFunc(calls, func(a, b Call) int {
		if c := a.At.Compare(b.At); c != 0 {
			return c
		}
		return strings.Compare(a.RemoteID, b.RemoteID)
	})
	if len(calls) > MaxCalls {
		calls = calls[len(calls)-MaxCalls:]
	}
	return calls
}

type Amount string

func (a *Amount) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if len(s) > 64 || s == "null" {
		*a = ""
		return nil
	}
	*a = Amount(strings.Trim(s, `"`))
	return nil
}
