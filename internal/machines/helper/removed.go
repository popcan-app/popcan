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
	began := time.Now()
	for {
		again := h.askGone
		if done := h.endRemoved(ctx); !done && (h.wasTold() || time.Since(began) < h.askGone) {
			again = h.againGone
		} else if !h.wasTold() {
			h.mayRun()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(again):
		}
	}
}

// mayRun lets the apps start. Until then nobody knows whether this machine was removed while it was off.
func (h *Helper) mayRun() { h.runOnce.Do(func() { close(h.runs) }) }

// wasTold says that the main machine removed this one and did not call again since.
func (h *Helper) wasTold() bool {
	h.mu.Lock()
	machine := h.bond.Joined.Machine
	h.mu.Unlock()
	var was removal
	// The word is about one bond: this machine may have joined again since.
	return h.files.read(removedFile, &was) == nil && was.Machine == machine
}

// endRemoved answers false while it is not known whether this machine was removed, or while something still runs after it.
func (h *Helper) endRemoved(ctx context.Context) bool {
	h.mu.Lock()
	machine := h.bond.Joined.Machine
	h.mu.Unlock()
	if !h.wasTold() {
		if time.Since(time.Unix(0, h.heard.Load())) < h.askGone {
			return true
		}
		if removed, said := h.wasRemoved(ctx); !removed {
			return said
		}
		h.off.Store(false)
		h.o.Log.Warn("the main machine removed this one, so its apps and its phone are turned off; their data stays, and so does a database of its time as the main machine")
		if err := h.files.write(removedFile, removal{Machine: machine}); err != nil {
			h.o.Log.Warn("that this machine was removed is not written down", "err", err)
		}
	}
	if h.off.Load() {
		return true
	}
	err := h.turnOff(ctx)
	if err == nil {
		h.off.Store(true)
	} else if ctx.Err() == nil && !errors.Is(err, errNotOff) {
		h.o.Log.Warn("a machine that was removed did not turn everything off", "err", err)
	}
	return err == nil
}

// back forgets a removal once the main machine calls: it has the machine again, as after a backup of before was restored.
func (h *Helper) back() {
	h.off.Store(false)
	if err := h.files.remove(removedFile); err != nil {
		h.o.Log.Warn("a removal that no longer counts is not forgotten", "err", err)
	}
	h.mayRun()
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

// wasRemoved believes only an answer to this very question that the main key made, and of no older main machine. said is
// false when nobody answered anything.
func (h *Helper) wasRemoved(ctx context.Context) (removed, said bool) {
	h.mu.Lock()
	b := h.bond
	h.mu.Unlock()
	key, err := wire.ParsePrivateKey(b.Key)
	if err != nil || h.o.HTTP == nil {
		return false, true
	}
	said = b.Joined.Panel == "" && b.Last.Panel == ""
	for i, panel := range []string{b.Joined.Panel, b.Last.Panel} {
		if panel == "" || i == 1 && panel == b.Joined.Panel {
			continue
		}
		yes, word := h.saysRemoved(ctx, key, b, panel)
		if yes {
			return true, true
		}
		said = said || word
	}
	return false, said
}

func (h *Helper) saysRemoved(ctx context.Context, key wire.PrivateKey, b bond, panel string) (removed, said bool) {
	ask, err := key.AskRemoved(b.Joined.Main, rand.Reader)
	if err != nil {
		return false, false
	}
	body, err := json.Marshal(ask)
	if err != nil {
		return false, false
	}
	ctx, stop := context.WithTimeout(ctx, tryLasts)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(panel, "/")+wire.RemovedPath, bytes.NewReader(body))
	if err != nil {
		return false, false
	}
	res, err := h.o.HTTP.Do(req)
	if err != nil {
		return false, false
	}
	defer func() { _ = res.Body.Close() }()
	var word wire.Removed
	return res.StatusCode == http.StatusOK && wire.Decode(res.Body, wire.MaxMessage, &word) == nil &&
		word.Term >= b.Joined.Term.Number && key.WasRemoved(b.Joined.Main, ask, word), true
}
