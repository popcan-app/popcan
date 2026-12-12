package chatref

import "context"

type Ref struct {
	Chat       string
	Agent      string
	Connection string
	External   bool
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
