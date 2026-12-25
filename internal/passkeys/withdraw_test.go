package passkeys_test

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/asks"
)

type waitingAsks struct {
	*fakeAsks
	waits chan struct{}
}

// Wait answers as the store does when it cannot read the request any more.
func (a waitingAsks) Wait(ctx context.Context, _ string, _ time.Duration) (asks.Ask, error) {
	close(a.waits)
	<-ctx.Done()
	return asks.Ask{}, ctx.Err()
}

func TestAnEndedRequestTakesItsQuestionBack(t *testing.T) {
	t.Parallel()
	w := waitingAsks{&fakeAsks{status: asks.StatusPending}, make(chan struct{})}
	h := startWith(t, w.fakeAsks, w)
	cred := h.create(t)
	h.srv.Emit("passkey.get", map[string]any{"requestId": "g1", "credentialId": cred, "rpId": "example.com", "clientDataHash": hashB64()})
	<-w.waits
	h.srv.Emit("passkey.cancel", map[string]any{"requestId": "g1"})
	if r := h.waitResponse(t); r.Error != "cancelled" {
		t.Fatalf("%+v", r)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.withdrawn) != 1 || w.withdrawn[0] == "" {
		t.Fatalf("withdrawn %q", w.withdrawn)
	}
}
