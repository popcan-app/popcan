package voice

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"
)

var (
	ErrInvalid     = errors.New("voice: invalid input")
	ErrUnknown     = errors.New("voice: unknown account")
	ErrAuth        = errors.New("voice: credentials rejected")
	ErrUnreachable = errors.New("voice: peer unreachable")
	ErrBusy        = errors.New("voice: busy")
	ErrDeclined    = errors.New("voice: declined")
	ErrNoAnswer    = errors.New("voice: no answer")
	ErrCodec       = errors.New("voice: no common codec")
	ErrInsecure    = errors.New("voice: encryption required but not offered")
	ErrCertificate = errors.New("voice: the server's certificate is not trusted")
	ErrNotFound    = errors.New("voice: number not known to the server")
	ErrTooMany     = errors.New("voice: too many calls")
	ErrClosed      = errors.New("voice: call ended")
	ErrFailed      = errors.New("voice: call failed")
)

type Codec string

const (
	PCMU Codec = "PCMU"
	PCMA Codec = "PCMA"
)

const (
	SampleRate    = 8000
	FrameSamples  = 160
	FrameDuration = 20 * time.Millisecond
	MaxCalls      = 8
	MaxTrunks     = 32
	MaxOffers     = 16
)

type Transport string

const (
	UDP Transport = "udp"
	TCP Transport = "tcp"
	TLS Transport = "tls"
)

type Account struct {
	ID        string
	Host      string
	Port      int
	Transport Transport
	Domain    string
	Username  string
	AuthUser  string
	Password  string
	Secure    bool
	// Certificate is the SHA-256 of the one certificate the owner accepted, in hex; empty means the usual check.
	Certificate string
	Expiry      time.Duration
}

type Media struct {
	PublicIP netip.Addr
}

type Config struct {
	Trunks   []Account
	Media    Media
	MaxCalls int
}

type RegState string

const (
	RegOff         RegState = "off"
	RegRegistering RegState = "registering"
	RegRegistered  RegState = "registered"
	RegFailed      RegState = "failed"
)

// RegError is why a server did not take a registration.
type RegError string

const (
	RegAuth        RegError = "auth"
	RegUnknownUser RegError = "unknown"
	RegNoHost      RegError = "host"
	RegTimeout     RegError = "timeout"
	RegCertificate RegError = "certificate"
	RegConnect     RegError = "connect"
	RegRefused     RegError = "provider"
)

type Registration struct {
	Account string
	State   RegState
	Error   RegError
	// Certificate is the SHA-256 of the certificate that was not accepted, in hex.
	Certificate string
	// Unseen means that a server reached over TCP or TLS did not say by which address it sees the account. Its calls
	// arrive only when it sends them over the connection that is open.
	Unseen  bool
	At      time.Time
	Expires time.Time
}

type Verification string

const (
	Unverified Verification = ""
	Passed     Verification = "passed"
	Failed     Verification = "failed"
)

type Party struct {
	Number    string
	Name      string
	Anonymous bool
	Verified  Verification
}

type Rejection int

const (
	RejectBusy        Rejection = 486
	RejectDecline     Rejection = 603
	RejectUnavailable Rejection = 480
)

type DialRequest struct {
	Account string
	To      string
	From    string
}

type Leg interface {
	ID() string
	Codec() Codec
	ReadFrame(ctx context.Context) ([]byte, error)
	WriteFrame(frame []byte) error
	DTMF() <-chan rune
	SendDTMF(ctx context.Context, digit rune) error
	Hangup(ctx context.Context) error
	Done() <-chan struct{}
}

// PanelLeg is the browser's side of a call. Ready is closed once its sound goes both ways; a leg that never gets there ends.
type PanelLeg interface {
	Leg
	Ready() <-chan struct{}
}

type Offer interface {
	ID() string
	Account() string
	From() Party
	To() string
	Ring(ctx context.Context) error
	Answer(ctx context.Context) (Leg, error)
	Reject(ctx context.Context, r Rejection) error
	Gone() <-chan struct{}
}

type Phone interface {
	Configure(ctx context.Context, c Config) error
	Registrations() []Registration
	Dial(ctx context.Context, r DialRequest) (Leg, error)
	Incoming() <-chan Offer
	Close() error
}

func ValidDigit(r rune) bool {
	return (r >= '0' && r <= '9') || r == '*' || r == '#' || (r >= 'A' && r <= 'D')
}

func ValidToken(s string, maxLen int) bool {
	if s == "" || len(s) > maxLen {
		return false
	}
	for _, r := range s {
		ok := alnum(r) || strings.ContainsRune("-_.!~*'()+%", r)
		if !ok {
			return false
		}
	}
	return true
}

func validFingerprint(s string) bool {
	return len(s) == 64 && strings.Trim(s, "0123456789abcdef") == ""
}

func alnum(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}

func ValidHost(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return true
	}
	for label := range strings.SplitSeq(s, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !alnum(r) && r != '-' {
				return false
			}
		}
	}
	return true
}

func (c Config) Validate() error {
	if len(c.Trunks) > MaxTrunks || c.MaxCalls < 0 || c.MaxCalls > 256 {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, a := range c.Trunks {
		if err := a.Validate(); err != nil || seen[a.ID] {
			return ErrInvalid
		}
		seen[a.ID] = true
	}
	return nil
}

func (a Account) Validate() error {
	switch {
	case !ValidToken(a.ID, 64):
	case !ValidHost(a.Host):
	case a.Port < 0 || a.Port > 65535:
	case !slices.Contains([]Transport{UDP, TCP, TLS}, a.Transport):
	case a.Secure && a.Transport != TLS:
	case a.Domain != "" && !ValidHost(a.Domain):
	case !ValidToken(a.Username, 128):
	case a.AuthUser != "" && !ValidToken(a.AuthUser, 128):
	case len(a.Password) > 256:
	case a.Certificate != "" && (a.Transport != TLS || !validFingerprint(a.Certificate)):
	case a.Expiry < 0 || a.Expiry > 24*time.Hour:
	default:
		return nil
	}
	return ErrInvalid
}
