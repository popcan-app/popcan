package devicesapi

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/sidecar"
)

const (
	FrameKeyframe   = 1
	FrameHeaderSize = 9
	videoQueue      = 16
	videoQueueBytes = 8 << 20
	videoOpenWait   = 15 * time.Second
	keyframeGap     = 250 * time.Millisecond
	iFrameInterval  = 10
)

type VideoParams struct {
	MaxSize int
	MaxFPS  int
	BitRate int
	Use     StreamUse
}

func (p VideoParams) Capped(r FrameRates) VideoParams {
	c := r.For(p.Use)
	if p.MaxFPS == 0 || p.MaxFPS > c {
		p.MaxFPS = c
	}
	return p
}

func ParseVideoParams(q map[string][]string) (VideoParams, error) {
	use, ok := parseUse(q)
	if !ok {
		return VideoParams{}, devices.ErrInvalid
	}
	p := VideoParams{MaxSize: 1280, BitRate: 4_000_000, Use: use}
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
	if err := errors.Join(get("maxSize", 0, 4096, &p.MaxSize), get("maxFps", 1, 60, &p.MaxFPS), get("bitRate", 100_000, 20_000_000, &p.BitRate)); err != nil {
		return VideoParams{}, devices.ErrInvalid
	}
	return p, nil
}

func EncodeFrame(key bool, ts time.Duration, data []byte) []byte {
	b := make([]byte, FrameHeaderSize+len(data))
	if key {
		b[0] = FrameKeyframe
	}
	binary.BigEndian.PutUint64(b[1:FrameHeaderSize], uint64(max(ts.Microseconds(), 0)))
	copy(b[FrameHeaderSize:], data)
	return b
}

type videoNotice struct {
	Type   string `json:"type"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Codec  string `json:"codec"`
}

type videoMark struct {
	Type string `json:"type"`
	ID   int64  `json:"id"`
}

type videoQuality struct {
	Type    string `json:"type"`
	Reduced bool   `json:"reduced"`
}

type outMsg struct {
	text  any
	frame []byte
	mark  int64
}

func (h *Handler) video(w http.ResponseWriter, r *http.Request) {
	display, err := strconv.Atoi(r.PathValue("display"))
	if err != nil || display < 0 || display > 1000000 {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	p, err := ParseVideoParams(r.URL.Query())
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
	if client, err = h.asked(r.Context(), client); err == nil && client.Agent() && h.excluded != nil && len(h.excluded(r.Context())) > 0 {
		err = agenttools.ErrDenied
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	defer h.m.WatchDisplay(display)()
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(maxInputMsg)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	code := h.runVideo(ctx, cancel, ws, client, display, p)
	if code != "" && ctx.Err() == nil {
		_ = writeJSON(ctx, ws, streamNotice{Type: "error", Code: code})
	}
	_ = ws.Close(websocket.StatusNormalClosure, code)
}

func (h *Handler) runVideo(ctx context.Context, cancel context.CancelFunc, ws *websocket.Conn, c *deviceapi.Client, display int, p VideoParams) string {
	if !c.Hello().Has("screen") {
		return "unsupported"
	}
	octx, ocancel := context.WithTimeout(ctx, videoOpenWait)
	defer ocancel()
	conn, err := h.m.Socket(octx, "screen")
	if err != nil {
		if errors.Is(err, sidecar.ErrBusy) {
			return "busy"
		}
		return "failed"
	}
	frames := c.Hello().Has("screenFrames")
	scr, err := deviceapi.OpenScreen(octx, conn, deviceapi.ScreenRequest{Framed: frames, Display: display, MaxSize: p.MaxSize, BitRate: p.BitRate, MaxFPS: p.MaxFPS, IFrameInterval: iFrameInterval}, deviceapi.ScreenOptions{})
	if err != nil {
		_ = conn.Close()
		switch code := deviceapi.Code(err); code {
		case "not_found", "busy":
			return code
		case "rejected", "bad_params":
			return "unsupported"
		}
		return "failed"
	}
	defer scr.Close()
	width, height, err := displaySize(octx, c, display)
	if err != nil {
		return "not_found"
	}
	hd := scr.Header()
	if writeJSON(ctx, ws, videoNotice{Type: "video", Width: hd.Width, Height: hd.Height, Codec: hd.Codec}) != nil ||
		writeJSON(ctx, ws, streamNotice{Type: "size", Width: width, Height: height}) != nil {
		return ""
	}
	v := &videoPump{scr: scr, c: c, display: display, width: width, height: height, out: make(chan outMsg, videoQueue), start: time.Now(), waitKey: true}
	if frames && scr.Header().Framed {
		v.pace, v.rate = newPace(p.BitRate), p.BitRate
		if writeJSON(ctx, ws, videoMark{Type: "mark", ID: v.pace.first(0)}) != nil {
			return ""
		}
	}
	go func() {
		defer cancel()
		h.readInput(ctx, ws, c, display, v, nil)
	}()
	go v.run(ctx)
	for m := range v.out {
		var err error
		if m.frame != nil {
			wctx, wcancel := context.WithTimeout(ctx, frameWait)
			err = ws.Write(wctx, websocket.MessageBinary, m.frame)
			wcancel()
			v.queued.Add(-int64(len(m.frame)))
			if err == nil && m.mark != 0 {
				err = writeJSON(ctx, ws, videoMark{Type: "mark", ID: m.mark})
			}
		} else {
			err = writeJSON(ctx, ws, m.text)
		}
		if err != nil {
			return ""
		}
	}
	if ctx.Err() != nil {
		return ""
	}
	if c.Err() != nil {
		return "disconnected"
	}
	return "ended"
}

func displaySize(ctx context.Context, c *deviceapi.Client, display int) (int, int, error) {
	ds, err := c.Displays(ctx)
	if err != nil {
		return 0, 0, err
	}
	for _, d := range ds {
		if d.ID == display {
			return d.Width, d.Height, nil
		}
	}
	return 0, 0, devices.ErrNotFound
}

type videoPump struct {
	scr     *deviceapi.Screen
	c       *deviceapi.Client
	display int
	width   int
	height  int
	out     chan outMsg
	queued  atomic.Int64
	start   time.Time
	waitKey bool
	sps     []byte
	config  []byte
	mu      sync.Mutex
	lastKey time.Time
	askKey  *time.Timer
	pace    *pace
	rate    int
	reduced bool
}

func (v *videoPump) told(m InputMessage) {
	switch {
	case m.Type == "keyframe":
		v.keyframe()
	case v.pace != nil && v.pace.answered(time.Since(v.start), m.ID):
		v.keyframe()
	}
}

// fit asks the phone for what the line carries, and says whether a frame may go out now.
func (v *videoPump) fit() bool {
	if v.pace == nil {
		return true
	}
	now := time.Since(v.start)
	if r := v.pace.decide(now); r != v.rate && v.scr.SetBitRate(r) == nil {
		v.rate = r
	}
	if less := v.rate < v.pace.top/2 || v.reduced && v.rate < v.pace.top; less != v.reduced {
		select {
		case v.out <- outMsg{text: videoQuality{Type: "quality", Reduced: less}}:
			v.reduced = less
		default:
		}
	}
	return !v.pace.full(now)
}

func (v *videoPump) keyframe() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.askKey != nil {
		return
	}
	if wait := keyframeGap - time.Since(v.lastKey); wait > 0 {
		v.askKey = time.AfterFunc(wait, v.askAgain)
		return
	}
	v.lastKey = time.Now()
	_ = v.scr.RequestKeyframe()
}

func (v *videoPump) askAgain() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.askKey == nil {
		return
	}
	v.askKey, v.lastKey = nil, time.Now()
	_ = v.scr.RequestKeyframe()
}

func (v *videoPump) keyframeSent() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.askKey != nil {
		v.askKey.Stop()
		v.askKey = nil
	}
}

func (v *videoPump) run(ctx context.Context) {
	defer close(v.out)
	defer v.keyframeSent()
	for {
		u, err := v.scr.Next(ctx)
		if err != nil {
			return
		}
		if u.SPS != nil && !bytes.Equal(u.SPS, v.sps) {
			if v.sps != nil && !v.resized(ctx) {
				return
			}
			v.sps = bytes.Clone(u.SPS)
		}
		if u.Config != nil {
			v.config = bytes.Clone(u.Config)
		}
		if u.Gap {
			v.waitKey = true
		}
		if !v.fit() {
			v.waitKey = true
			continue
		}
		if v.waitKey && !u.Keyframe {
			v.keyframe()
			continue
		}
		data := u.Data
		if u.Keyframe && u.SPS == nil && v.config != nil {
			data = append(slices.Clip(v.config), u.Data...)
		}
		size := int64(FrameHeaderSize + len(data))
		if len(v.out) == cap(v.out) || v.queued.Load()+size > videoQueueBytes {
			v.waitKey = true
			if v.pace != nil {
				v.pace.dropped()
			}
			v.keyframe()
			continue
		}
		v.waitKey = false
		if u.Keyframe {
			v.keyframeSent()
		}
		v.queued.Add(size)
		at := time.Since(v.start)
		m := outMsg{frame: EncodeFrame(u.Keyframe, at, data)}
		if v.pace != nil {
			m.mark = v.pace.frame(at, len(m.frame))
		}
		v.out <- m
	}
}

func (v *videoPump) resized(ctx context.Context) bool {
	dctx, cancel := context.WithTimeout(ctx, callWait)
	w, h, err := displaySize(dctx, v.c, v.display)
	cancel()
	if err != nil || (w == v.width && h == v.height) {
		return ctx.Err() == nil
	}
	v.width, v.height = w, h
	select {
	case v.out <- outMsg{text: streamNotice{Type: "size", Width: w, Height: h}}:
		return true
	case <-ctx.Done():
		return false
	}
}
