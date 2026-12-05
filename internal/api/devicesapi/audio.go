package devicesapi

import (
	"context"
	"encoding/binary"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/sidecar"
)

const (
	AudioHeaderSize = 8
	audioQueue      = 50
	audioWriteWait  = 2 * time.Second
	audioBitrate    = 96_000
)

type audioNotice struct {
	Type       string `json:"type"`
	Codec      string `json:"codec"`
	SampleRate int    `json:"sampleRate"`
	Channels   int    `json:"channels"`
	PreSkip    int    `json:"preSkip"`
	OpusHead   []byte `json:"opusHead"`
}

func EncodeAudio(p deviceapi.AudioPacket) []byte {
	b := make([]byte, AudioHeaderSize+len(p.Data))
	binary.BigEndian.PutUint64(b[:AudioHeaderSize], uint64(max(p.PTS.Microseconds(), 0)))
	copy(b[AudioHeaderSize:], p.Data)
	return b
}

func (h *Handler) audio(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !devices.ValidID(id) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if !h.streams.try() {
		http.Error(w, "too many streams", http.StatusServiceUnavailable)
		return
	}
	defer h.streams.done()
	client, release, err := h.m.Acquire(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	defer release()
	defer h.m.Watch(id)()
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ctx := ws.CloseRead(r.Context())
	code := h.runAudio(ctx, ws, id, client)
	if code != "" && ctx.Err() == nil {
		_ = writeJSON(ctx, ws, streamNotice{Type: "error", Code: code})
	}
	_ = ws.Close(websocket.StatusNormalClosure, code)
}

func (h *Handler) runAudio(ctx context.Context, ws *websocket.Conn, id string, c *deviceapi.Client) string {
	if !c.Hello().Has(deviceapi.FeatureAudioOut) {
		return "unsupported"
	}
	octx, ocancel := context.WithTimeout(ctx, videoOpenWait)
	conn, err := h.m.Socket(octx, id, "audio")
	if err != nil {
		ocancel()
		if errors.Is(err, sidecar.ErrBusy) {
			return "busy"
		}
		return "failed"
	}
	a, err := deviceapi.OpenAudio(octx, conn, deviceapi.AudioRequest{Format: deviceapi.AudioOpus, SampleRate: 48000, Channels: 2, Bitrate: audioBitrate})
	ocancel()
	if err != nil {
		_ = conn.Close()
		if deviceapi.Code(err) == "busy" {
			return "busy"
		}
		return "failed"
	}
	defer a.Close()
	stop := context.AfterFunc(ctx, func() { _ = a.Close() })
	defer stop()
	hd := a.Header
	if writeJSON(ctx, ws, audioNotice{Type: "audio", Codec: "opus", SampleRate: hd.SampleRate, Channels: hd.Channels, PreSkip: hd.PreSkip, OpusHead: hd.OpusHead}) != nil {
		return ""
	}
	out := make(chan []byte, audioQueue)
	go func() {
		defer close(out)
		for {
			p, err := a.Next()
			if err != nil {
				return
			}
			select {
			case out <- EncodeAudio(p):
			default:
			}
		}
	}()
	for b := range out {
		wctx, cancel := context.WithTimeout(ctx, audioWriteWait)
		err := ws.Write(wctx, websocket.MessageBinary, b)
		cancel()
		if err != nil {
			return ""
		}
	}
	if ctx.Err() != nil {
		return ""
	}
	return "ended"
}
