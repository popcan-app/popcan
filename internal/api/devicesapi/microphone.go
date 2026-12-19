package devicesapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/sidecar"
)

// microphone feeds the panel's microphone to the phone: binary messages of PCM16 little-endian, 48 kHz, mono, which
// the apps on the phone record as their microphone. Only the owner's session speaks for the owner.
func (h *Handler) microphone(w http.ResponseWriter, r *http.Request) {
	if p, ok := api.PrincipalFrom(r.Context()); !ok || p.Kind != "owner" {
		http.Error(w, "the microphone is for the owner's panel session", http.StatusForbidden)
		return
	}
	if !h.streams.try() {
		http.Error(w, "too many streams", http.StatusServiceUnavailable)
		return
	}
	defer h.streams.done()
	client, release, err := h.m.Acquire(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	defer release()
	defer h.m.Watch()()
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(deviceapi.MaxMicrophoneChunk)
	ctx := r.Context()
	code := h.runMicrophone(ctx, ws, client)
	if code != "" && ctx.Err() == nil {
		_ = writeJSON(ctx, ws, streamNotice{Type: "error", Code: code})
	}
	_ = ws.Close(websocket.StatusNormalClosure, code)
}

func (h *Handler) runMicrophone(ctx context.Context, ws *websocket.Conn, c *deviceapi.Client) string {
	if !c.Hello().Has(deviceapi.FeatureMicrophone) {
		return "unsupported"
	}
	octx, ocancel := context.WithTimeout(ctx, videoOpenWait)
	conn, err := h.m.Socket(octx, "microphone")
	if err != nil {
		ocancel()
		if errors.Is(err, sidecar.ErrBusy) {
			return "busy"
		}
		return "failed"
	}
	mic, err := deviceapi.OpenMicrophone(octx, conn)
	ocancel()
	if err != nil {
		_ = conn.Close()
		return "failed"
	}
	defer mic.Close()
	h.said.open(true)
	defer h.said.open(false)
	if writeJSON(ctx, ws, streamNotice{Type: "microphone"}) != nil {
		return ""
	}
	for {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			return ""
		}
		if typ != websocket.MessageBinary || len(b) == 0 || len(b)%2 != 0 {
			_ = writeJSON(ctx, ws, streamNotice{Type: "error", Code: "bad_input"})
			continue
		}
		if err := mic.Write(h.said.mix(b)); err != nil {
			return "disconnected"
		}
	}
}
