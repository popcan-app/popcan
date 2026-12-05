package telephony

import (
	"context"
	"errors"
	"net/http"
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

const (
	MaxText   = 1600
	MaxEvents = 50
)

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
