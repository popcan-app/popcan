package chatref

import "context"

type Ref struct {
	Chat       string
	Agent      string
	Connection string
	External   bool
	// Client is the API token that opened the chat, empty in the owner's chats.
	Client string
	// Event is the kind of event that started the chat: whoever caused it has a say in what the chat does.
	Event string
	// Source is what opened the chat: the owner, a schedule, a repair or a client.
	Source string
	// Outside is the kind of event or caller from outside that a chat of any source, a repair too, works on. Its text may steer the chat.
	Outside string
	// Assist marks a chat the owner started by voice in Accessibility mode: its steps take no automatic approval.
	Assist bool
}

type key struct{}

func With(ctx context.Context, r Ref) context.Context { return context.WithValue(ctx, key{}, r) }

func From(ctx context.Context) (Ref, bool) {
	r, ok := ctx.Value(key{}).(Ref)
	return r, ok && r.Chat != ""
}

func Chat(ctx context.Context) string {
	r, _ := From(ctx)
	return r.Chat
}

func Client(ctx context.Context) string {
	r, _ := From(ctx)
	return r.Client
}

func Assist(ctx context.Context) bool {
	r, _ := From(ctx)
	return r.Assist
}

func Event(ctx context.Context) string {
	r, _ := From(ctx)
	return r.Event
}
