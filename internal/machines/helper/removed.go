package helper

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

type removal struct {
	Machine string `json:"machine"`
}

// gone turns off what runs here once the main machine says that it removed this one. The data stays until the owner
// deletes it or joins this machine again.
func (h *Helper) gone(ctx context.Context) {
	t := time.NewTicker(h.askGone)
	defer t.Stop()
	for {
		h.endRemoved(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (h *Helper) endRemoved(ctx context.Context) {
	h.mu.Lock()
	machine := h.bond.Joined.Machine
	h.mu.Unlock()
	var was removal
	// The word is about one bond: this machine may have joined again since.
	removed := h.files.read(removedFile, &was) == nil && was.Machine == machine
	if !removed {
		if time.Since(time.Unix(0, h.heard.Load())) < h.askGone || !h.wasRemoved(ctx) {
			return
		}
		h.off.Store(false)
		h.o.Log.Warn("the main machine removed this one, so its apps and its phone are turned off and keep their data")
		if err := h.files.write(removedFile, removal{Machine: machine}); err != nil {
			h.o.Log.Warn("that this machine was removed is not written down", "err", err)
		}
	}
	if h.off.Load() {
		return
	}
	if err := h.turnOff(ctx); err == nil {
		h.off.Store(true)
	} else if ctx.Err() == nil {
		h.o.Log.Warn("a machine that was removed did not turn everything off", "err", err)
	}
}

// back forgets a removal once the main machine calls: it has the machine again, as after a backup of before was restored.
func (h *Helper) back() {
	h.off.Store(false)
	if err := h.files.remove(removedFile); err != nil {
		h.o.Log.Warn("a removal that no longer counts is not forgotten", "err", err)
	}
}

func (h *Helper) turnOff(ctx context.Context) error {
	// An order still at work could start something after it was turned off.
	h.mu.Lock()
	h.stop()
	h.mu.Unlock()
	h.works.Wait()
	h.mu.Lock()
	h.base, h.stop = context.WithCancel(context.Background())
	h.mu.Unlock()
	apps := h.endApps(ctx, false)
	if r := h.o.Apps; apps == nil && r != nil && r.Known() && !r.Here() {
		apps = errNotOff
	}
	return errors.Join(apps, emptied(ctx, h.o.Phone, "", false))
}

// wasRemoved believes only an answer to this very question that the main key made, and of no older main machine.
func (h *Helper) wasRemoved(ctx context.Context) bool {
	h.mu.Lock()
	b := h.bond
	h.mu.Unlock()
	key, err := wire.ParsePrivateKey(b.Key)
	if err != nil || h.o.HTTP == nil {
		return false
	}
	return b.Joined.Panel != "" && h.saysRemoved(ctx, key, b, b.Joined.Panel) ||
		b.Last.Panel != "" && b.Last.Panel != b.Joined.Panel && h.saysRemoved(ctx, key, b, b.Last.Panel)
}

func (h *Helper) saysRemoved(ctx context.Context, key wire.PrivateKey, b bond, panel string) bool {
	ask, err := key.AskRemoved(b.Joined.Main, rand.Reader)
	if err != nil {
		return false
	}
	body, err := json.Marshal(ask)
	if err != nil {
		return false
	}
	ctx, stop := context.WithTimeout(ctx, tryLasts)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(panel, "/")+wire.RemovedPath, bytes.NewReader(body))
	if err != nil {
		return false
	}
	res, err := h.o.HTTP.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = res.Body.Close() }()
	var said wire.Removed
	return res.StatusCode == http.StatusOK && wire.Decode(res.Body, wire.MaxMessage, &said) == nil &&
		said.Term >= b.Joined.Term.Number && key.WasRemoved(b.Joined.Main, ask, said)
}
