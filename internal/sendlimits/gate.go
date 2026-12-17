package sendlimits

import (
	"context"

	"github.com/popcan-app/popcan/internal/askform"
)

// Message is what an agent, an API token or a skill run is about to send.
type Message struct {
	Channel string
	Count   int
	Sender  string
	// Key is everything the message is made of. The owner's yes is bound to it.
	Key     string
	Title   string
	Body    string
	Details string
}

// Pass is the answer to a message. With Stop the owner has to decide and nothing may leave yet. Place is empty when the
// owner already allowed this very message, which then counts towards no limit.
type Pass struct {
	Place string
	Stop  *askform.AskLimit
	// Task is the scheduled task the message is sent for.
	Task string
}

// Gate stands between the rules of mail and numbers and the moment a message leaves.
type Gate interface {
	// Pass takes the message's place in the limits. An error ends the send before anything is stored.
	Pass(ctx context.Context, m Message) (Pass, error)
	// Done follows every Pass without a Stop. left is false only when the message certainly never left.
	Done(ctx context.Context, m Message, p Pass, left bool)
}

// Open is a Gate without limits.
type Open struct{}

func (Open) Pass(context.Context, Message) (Pass, error) { return Pass{}, nil }

func (Open) Done(context.Context, Message, Pass, bool) {}
