package wire

import "context"

type anewKey struct{}

// Anew has a machine that was silent a moment ago asked again, and not answered for from memory. It is for a question whose
// answer decides whether something starts in its place.
func Anew(ctx context.Context) context.Context { return context.WithValue(ctx, anewKey{}, true) }

func AsksAnew(ctx context.Context) bool { return ctx.Value(anewKey{}) != nil }
