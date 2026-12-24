package devicesapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/signin"
)

const (
	maxFPS        = 15
	maxInputMsg   = 70 << 10
	frameWait     = 10 * time.Second
	maxFrameFails = 5
	sizeEvery     = time.Second
)

type StreamParams struct {
	FPS     int
	MaxSize int
	Quality int
	Use     StreamUse
}

func (p StreamParams) Capped(r FrameRates) StreamParams {
	p.FPS = min(p.FPS, r.For(p.Use))
	return p
}

func ParseStreamParams(q map[string][]string) (StreamParams, error) {
	use, ok := parseUse(q)
	if !ok {
		return StreamParams{}, devices.ErrInvalid
	}
	p := StreamParams{FPS: 5, MaxSize: 1280, Quality: 70, Use: use}
	get := func(k string, lo, hi int, dst *int) error {
		v := q[k]
		if len(v) == 0 || v[0] == "" {
			return nil
		}
		n, err := strconv.Atoi(v[0])
		if err != nil || n < lo || n > hi {
			return devices.ErrInvalid
		}
		*dst = n
		return nil
	}
	if err := errors.Join(get("fps", 1, maxFPS, &p.FPS), get("maxSize", 0, 4096, &p.MaxSize), get("quality", 10, 95, &p.Quality)); err != nil {
		return StreamParams{}, devices.ErrInvalid
	}
	return p, nil
}

type InputMessage struct {
	Type  string                 `json:"type"`
	X     int                    `json:"x"`
	Y     int                    `json:"y"`
	X2    int                    `json:"x2"`
	Y2    int                    `json:"y2"`
	MS    int                    `json:"ms"`
	Code  int                    `json:"code"`
	Meta  int                    `json:"meta"`
	Text  string                 `json:"text"`
	Touch []deviceapi.TouchEvent `json:"touch"`
}

func DecodeInput(b []byte) (InputMessage, error) {
	var m InputMessage
	if len(b) > maxInputMsg || json.Unmarshal(b, &m) != nil {
		return InputMessage{}, devices.ErrInvalid
	}
	inRange := func(v ...int) bool {
		for _, n := range v {
			if n < 0 || n > 100000 {
				return false
			}
		}
		return true
	}
	switch m.Type {
	case "tap":
		if !inRange(m.X, m.Y) {
			return InputMessage{}, devices.ErrInvalid
		}
	case "swipe":
		if !inRange(m.X, m.Y, m.X2, m.Y2) || m.MS < 0 || m.MS > 10000 {
			return InputMessage{}, devices.ErrInvalid
		}
	case "key":
		if m.Code < 1 || m.Code > 400 || m.Meta < 0 || m.Meta > 1<<20 {
			return InputMessage{}, devices.ErrInvalid
		}
	case "text":
		if m.Text == "" || len(m.Text) > 65536 || !utf8.ValidString(m.Text) {
			return InputMessage{}, devices.ErrInvalid
		}
	case "keyframe":
	case "touch":
		if len(m.Touch) == 0 || len(m.Touch) > 64 {
			return InputMessage{}, devices.ErrInvalid
		}
		for _, e := range m.Touch {
			switch e.Type {
			case "down", "move", "up", "cancel":
			default:
				return InputMessage{}, devices.ErrInvalid
			}
			if len(e.Pointers) > 10 || e.DelayMS < 0 || e.DelayMS > 60000 {
				return InputMessage{}, devices.ErrInvalid
			}
			for _, p := range e.Pointers {
				if !inRange(p.X, p.Y, p.ID) || p.ID > 9 {
					return InputMessage{}, devices.ErrInvalid
				}
			}
		}
	default:
		return InputMessage{}, devices.ErrInvalid
	}
	return m, nil
}

type streamNotice struct {
	Type   string `json:"type"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Code   string `json:"code,omitempty"`
}

func (h *Handler) stream(w http.ResponseWriter, r *http.Request) {
	display, err := strconv.Atoi(r.PathValue("display"))
	if err != nil || display < 0 || display > 1000000 {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	p, err := ParseStreamParams(r.URL.Query())
	if err != nil {
		http.Error(w, "invalid stream parameters", http.StatusBadRequest)
		return
	}
	p = p.Capped(h.frameRates(r.Context()))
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
	ws.SetReadLimit(maxInputMsg)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		defer cancel()
		h.readInput(ctx, ws, client, display, nil, nil)
	}()
	code := h.frames(ctx, ws, client, display, p, nil)
	if code != "" {
		_ = writeJSON(ctx, ws, streamNotice{Type: "error", Code: code})
		_ = ws.Close(websocket.StatusNormalClosure, code)
		return
	}
	_ = ws.Close(websocket.StatusNormalClosure, "")
}

func (h *Handler) frames(ctx context.Context, ws *websocket.Conn, c *deviceapi.Client, display int, p StreamParams, mask *signin.Mask) string {
	interval := time.Second / time.Duration(p.FPS)
	t := time.NewTicker(interval)
	defer t.Stop()
	var shot, size [2]int
	var measured time.Time
	fails := 0
	for {
		fctx, cancel := context.WithTimeout(ctx, frameWait)
		f, err := mask.Shot(fctx, c, display, p.MaxSize)
		told := size
		if now := time.Now(); err == nil && (shot != [2]int{f.Width, f.Height} || now.Sub(measured) >= sizeEvery) {
			if told[0], told[1], err = displaySize(fctx, c, display); err == nil {
				shot, measured = [2]int{f.Width, f.Height}, now
			}
		}
		cancel()
		switch {
		case ctx.Err() != nil:
			return ""
		case err != nil:
			code := deviceapi.Code(err)
			switch {
			case code == "unsupported" || (display == 0 && code == "not_found"):
				return "unsupported"
			case code == "not_found" || errors.Is(err, devices.ErrNotFound):
				return "not_found"
			case code == "not_ready" || code == "busy" || code == "timeout":
			default:
				fails++
			}
			if c.Err() != nil {
				return "disconnected"
			}
			if fails >= maxFrameFails {
				return "failed"
			}
		default:
			fails = 0
			if told != size {
				size = told
				if writeJSON(ctx, ws, streamNotice{Type: "size", Width: size[0], Height: size[1]}) != nil {
					return ""
				}
			}
			img, err := deviceapi.ToJPEG(f.PNG, p.Quality)
			if err != nil {
				fails++
				break
			}
			wctx, cancel := context.WithTimeout(ctx, frameWait)
			err = ws.Write(wctx, websocket.MessageBinary, img)
			cancel()
			if err != nil {
				return ""
			}
		}
		select {
		case <-ctx.Done():
			return ""
		case <-t.C:
		}
	}
}

func (h *Handler) readInput(ctx context.Context, ws *websocket.Conn, c *deviceapi.Client, display int, keyframe, acted func()) {
	for {
		typ, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageText {
			continue
		}
		m, err := DecodeInput(b)
		if err != nil {
			_ = writeJSON(ctx, ws, streamNotice{Type: "error", Code: "bad_input"})
			continue
		}
		if m.Type == "keyframe" {
			if keyframe != nil {
				keyframe()
			}
			continue
		}
		ictx, cancel := context.WithTimeout(ctx, callWait)
		if h.touch != nil && starts(m) && h.touch(ictx, display, m.Type == "text") != nil {
			cancel()
			_ = writeJSON(ctx, ws, streamNotice{Type: "error", Code: "rejected"})
			continue
		}
		if acted != nil && starts(m) {
			acted()
		}
		err = runInput(ictx, c, display, m)
		cancel()
		if err != nil {
			code := deviceapi.Code(err)
			if code == "" {
				code = "failed"
			}
			_ = writeJSON(ctx, ws, streamNotice{Type: "error", Code: code})
		}
	}
}

func starts(m InputMessage) bool {
	return m.Type != "touch" || slices.ContainsFunc(m.Touch, func(e deviceapi.TouchEvent) bool { return e.Type == "down" })
}

func runInput(ctx context.Context, c *deviceapi.Client, display int, m InputMessage) error {
	switch m.Type {
	case "tap":
		return c.Tap(ctx, display, m.X, m.Y, false)
	case "swipe":
		return c.Swipe(ctx, deviceapi.Swipe{Display: display, X1: m.X, Y1: m.Y, X2: m.X2, Y2: m.Y2, MS: m.MS})
	case "key":
		return c.Key(ctx, display, m.Code, m.Meta, false)
	case "text":
		return c.Commit(ctx, m.Text)
	case "touch":
		return c.Touch(ctx, display, m.Touch, false)
	}
	return devices.ErrInvalid
}

func writeJSON(ctx context.Context, ws *websocket.Conn, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, frameWait)
	defer cancel()
	return ws.Write(wctx, websocket.MessageText, b)
}

func writeErr(w http.ResponseWriter, err error) {
	e := Err(err)
	status := http.StatusInternalServerError
	if se, ok := e.(interface{ GetStatus() int }); ok {
		status = se.GetStatus()
	}
	http.Error(w, http.StatusText(status), status)
}

func (h *Handler) upload(w http.ResponseWriter, r *http.Request) {
	upload := r.PathValue("upload")
	hdr := deviceapi.UploadHeader{ID: upload, Name: r.URL.Query().Get("name"), Size: r.ContentLength}
	if hdr.Size <= 0 || hdr.Validate() != nil || deviceapi.IsOwnUpload(hdr.ID) {
		http.Error(w, "invalid upload: id, name and Content-Length are required", http.StatusBadRequest)
		return
	}
	if !h.uploads.try() {
		http.Error(w, "too many uploads", http.StatusServiceUnavailable)
		return
	}
	defer h.uploads.done()
	body := http.MaxBytesReader(w, r.Body, hdr.Size)
	res, err := h.m.Upload(r.Context(), hdr, body)
	if err != nil {
		writeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(res)
}

// Helper shows a display to someone the owner sent a help link, as pictures at a few frames a second with sign-in
// secrets hidden as for anyone but the owner. With control it takes their taps, swipes, keys and text through the same
// checks as the owner's stream, and tells acted of each. The stream ends with ctx.
func (h *Handler) Helper(ctx context.Context, w http.ResponseWriter, r *http.Request, display int, control bool, acted func()) {
	if !h.streams.try() {
		http.Error(w, "too many streams", http.StatusServiceUnavailable)
		return
	}
	defer h.streams.done()
	client, release, err := h.m.Acquire(ctx)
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
	ws.SetReadLimit(maxInputMsg)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if control {
		go func() {
			defer cancel()
			h.readInput(ctx, ws, client, display, nil, acted)
		}()
	} else {
		ctx = ws.CloseRead(ctx)
	}
	code := h.frames(ctx, ws, client, display, StreamParams{FPS: 4, MaxSize: 1280, Quality: 70}, h.secrets)
	if code == "" && ctx.Err() != nil {
		code = "ended"
	}
	_ = writeJSON(context.WithoutCancel(ctx), ws, streamNotice{Type: "error", Code: code})
	_ = ws.Close(websocket.StatusNormalClosure, code)
}
