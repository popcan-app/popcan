package voicetest

import (
	"context"
	"testing"

	"github.com/popcan-app/popcan/internal/voice"
)

type Env struct {
	Phone   voice.Phone
	Far     Far
	Config  voice.Config
	Account string
}

type Call struct {
	From      string
	Name      string
	Anonymous bool
	To        string
	Plain     bool
}

const (
	CodeAnswered    = 200
	CodeBusy        = 486
	CodeDeclined    = 603
	CodeUnavailable = 480
	CodeCancelled   = 487
	CodeNotAccepted = 488
)

type Far interface {
	Call(ctx context.Context, c Call) (Outbound, error)
	NextDial(ctx context.Context) (Inbound, error)
}

type Outbound interface {
	Ringing() <-chan struct{}
	Result(ctx context.Context) (Leg, int, error)
	Cancel(ctx context.Context) error
}

type Inbound interface {
	To() string
	From() string
	Ring(ctx context.Context) error
	Answer(ctx context.Context) (Leg, error)
	Reject(ctx context.Context, code int) error
	Cancelled() <-chan struct{}
}

type Leg interface {
	WriteFrame(frame []byte) error
	ReadFrame(ctx context.Context) ([]byte, error)
	SendDTMF(ctx context.Context, digit rune) error
	DTMF() <-chan rune
	Hangup(ctx context.Context) error
	Done() <-chan struct{}
}

type Registrar interface {
	Bindings() int
}

type Securer interface {
	SecureConfig() voice.Config
	AnswerPlain(on bool)
}

type Attacker interface {
	Stranger(ctx context.Context) error
	Replay(ctx context.Context) error
	Malformed(ctx context.Context) error
	Oversized(ctx context.Context) error
}

func Run(t *testing.T, factory func(t *testing.T) Env) {
	t.Helper()
	cases := []struct {
		name string
		fn   func(t *testing.T, e Env)
	}{
		{"register", testRegister},
		{"register_auth_failure", testRegisterAuthFailure},
		{"registrations_sorted", testRegistrationsSorted},
		{"unregister_on_removal", testUnregister},
		{"invalid_config_changes_nothing", testInvalidConfig},
		{"incoming_answered", testIncomingAnswered},
		{"incoming_far_hangup", testIncomingFarHangup},
		{"incoming_caller_cancel", testCallerCancel},
		{"incoming_rejections", testRejections},
		{"incoming_anonymous", testAnonymous},
		{"dial_answered", testDialAnswered},
		{"dial_failures", testDialFailures},
		{"dial_cancel", testDialCancel},
		{"dial_invalid", testDialInvalid},
		{"leg_input_checks", testLegInput},
		{"max_calls", testMaxCalls},
		{"max_offers", testMaxOffers},
		{"stranger_rejected", testStranger},
		{"attacks", testAttacks},
		{"secure", testSecure},
		{"close", testClose},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.fn(t, factory(t))
		})
	}
}
