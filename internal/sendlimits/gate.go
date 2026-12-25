package sendlimits

import (
	"context"
	"strconv"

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
	// To are the recipients, as the owner reads them.
	To []string
	// Thread, Mail and Failure say what became of it, for Done.
	Thread  string
	Mail    string
	Failure string
}

// SMSTitle is the title of every request to send an SMS. Deleting a conversation finds its requests by it.
func SMSTitle(to string) string { return "Send an SMS to " + to }

// Effect is what letting it go does, for the owner's request.
func (m Message) Effect() string {
	to := "1 recipient"
	if len(m.To) == 1 {
		to = m.To[0]
	} else if len(m.To) > 1 {
		to = strconv.Itoa(len(m.To)) + " recipients"
	}
	if m.Channel == Mail {
		return "Sends this mail to " + to + "."
	}
	return "Sends this SMS to " + to + "."
}

// Pass is the answer to a message. With Ask or Stop the owner has to decide and nothing may leave yet. Place is empty when the
// owner already allowed this very message, which then counts towards no limit.
type Pass struct {
	Place string
	Stop  *askform.AskLimit
	// Ask says that the owner is asked although no limit stopped the message.
	Ask bool
	// Grant is what an "always" of the owner covers, when they may give one.
	Grant string
	// Task is the scheduled task the message is sent for.
	Task string
	// Item is the owner's request that let the message go. Done puts what became of it there.
	Item string
}

// Gate stands between the rules of mail and numbers and the moment a message leaves.
type Gate interface {
	// Pass takes the message's place in the limits. An error ends the send before anything is stored.
	Pass(ctx context.Context, m Message) (Pass, error)
	// Done follows every Pass that lets the message go. left is false only when the message certainly never left.
	Done(ctx context.Context, m Message, p Pass, left bool)
}

// Waits says whether the owner decides about the message.
func (p Pass) Waits() bool { return p.Ask || p.Stop != nil }

// Closed is a Gate that lets nothing go without the owner.
type Closed struct{}

func (Closed) Pass(context.Context, Message) (Pass, error) { return Pass{Ask: true}, nil }

func (Closed) Done(context.Context, Message, Pass, bool) {}
