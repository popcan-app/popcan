package chatref

import (
	"context"
	"testing"
)

func TestFrom(t *testing.T) {
	for _, tc := range []struct {
		name string
		ctx  context.Context
		want Ref
		ok   bool
	}{
		{"none", context.Background(), Ref{}, false},
		{"empty chat", With(context.Background(), Ref{Agent: "a"}), Ref{Agent: "a"}, false},
		{"set", With(context.Background(), Ref{Chat: "chat_1", Agent: "Claude"}), Ref{Chat: "chat_1", Agent: "Claude"}, true},
		{"cancel keeps it", func() context.Context {
			ctx, cancel := context.WithCancel(With(context.Background(), Ref{Chat: "chat_2"}))
			cancel()
			return context.WithoutCancel(ctx)
		}(), Ref{Chat: "chat_2"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := From(tc.ctx)
			if got != tc.want || ok != tc.ok || Chat(tc.ctx) != map[bool]string{true: tc.want.Chat}[tc.ok] {
				t.Fatalf("From = %+v %v, want %+v %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}
