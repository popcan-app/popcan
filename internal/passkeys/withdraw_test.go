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

func (a waitingAsks) Wait(ctx context.Context, id string, _ time.Duration) (asks.Ask, error) {
	close(a.waits)
	<-ctx.Done()
	return asks.Ask{ID: id, Status: asks.StatusPending}, ctx.Err()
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
	if w.withdrawn != 1 {
		t.Fatalf("withdrawn %d times", w.withdrawn)
	}
}
