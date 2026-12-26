package helper

import (
	"context"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
	plans "github.com/popcan-app/popcan/internal/serverapps/spec"
)

type endlessPull struct{ Apps }

func (endlessPull) Pull(ctx context.Context, _ []plans.Image, _ func(devices.Fetched)) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestDownloadsOfAppsDoNotHoldBackThePhone(t *testing.T) {
	t.Parallel()
	p := bonded(t)
	create(t, p)
	p.o.Apps = endlessPull{}
	h := p.start(t)
	pull := order(t, wire.AppPull, wire.App{})
	for range maxRunning {
		if _, err := h.Take(again(pull)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Take(again(pull)); !errors.Is(err, wire.ErrFull) {
		t.Errorf("one too many: %v", err)
	}
	done(t, h, order(t, wire.PhoneStart, phone(wire.Phone{})))
}
