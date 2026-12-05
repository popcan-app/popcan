package deviceapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"time"
)

const (
	MaxCameraImage  = 16 << 20
	MaxCameraFrame  = 16 << 20
	maxFeedAnswer   = 4 << 10
	feedAnswerWait  = 10 * time.Second
	FeatureStorage  = "deviceStorage"
	FeatureSuppress = "imeSuppress"
	FeatureAudioOut = "audioOut"
)

var ErrRefused = errors.New("deviceapi: the device refused the stream")

func ValidCamera(c string) bool { return c == "back" || c == "front" || c == "both" }

func ImageKind(b []byte) string {
	switch {
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "jpeg"
	case len(b) >= 8 && bytes.Equal(b[:8], []byte("\x89PNG\r\n\x1a\n")):
		return "png"
	case len(b) >= 12 && bytes.Equal(b[:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")):
		return "webp"
	}
	return ""
}

type CameraFeed struct {
	conn net.Conn
	w    *bufio.Writer
}

func OpenCameraFeed(ctx context.Context, conn net.Conn, camera string) (*CameraFeed, error) {
	if !ValidCamera(camera) {
		return nil, ErrInvalid
	}
	deadline := time.Now().Add(feedAnswerWait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	head, _ := json.Marshal(map[string]string{"camera": camera, "format": "jpeg"})
	if _, err := conn.Write(append(head, '\n')); err != nil {
		return nil, ErrClosed
	}
	line, err := readLine(bufio.NewReaderSize(conn, 512), maxFeedAnswer)
	if err != nil {
		if errors.Is(err, ErrTooLarge) || errors.Is(err, ErrProtocol) {
			return nil, err
		}
		return nil, ErrClosed
	}
	if err := DecodeFeedAnswer(line); err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return &CameraFeed{conn: conn, w: bufio.NewWriterSize(conn, 64<<10)}, nil
}

func DecodeFeedAnswer(line []byte) error {
	if len(line) > maxFeedAnswer {
		return ErrTooLarge
	}
	var a struct {
		OK bool `json:"ok"`
	}
	if json.Unmarshal(bytes.TrimRight(line, "\r\n"), &a) != nil {
		return ErrProtocol
	}
	if !a.OK {
		return ErrRefused
	}
	return nil
}

func (f *CameraFeed) Send(frame []byte) error {
	if len(frame) == 0 || len(frame) > MaxCameraFrame {
		return ErrInvalid
	}
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(frame)))
	if _, err := f.w.Write(n[:]); err != nil {
		return ErrClosed
	}
	if _, err := f.w.Write(frame); err != nil {
		return ErrClosed
	}
	if err := f.w.Flush(); err != nil {
		return ErrClosed
	}
	return nil
}

func (f *CameraFeed) Close() error { return f.conn.Close() }

type Storage struct {
	DataBytes int64 `json:"dataBytes"`
	DataTotal int64 `json:"dataTotal"`
}

func (c *Client) DeviceStorage(ctx context.Context) (Storage, error) {
	var out Storage
	if err := c.Call(ctx, "device.storage", nil, &out); err != nil {
		return Storage{}, err
	}
	if out.DataBytes < 0 || out.DataTotal < 0 {
		return Storage{}, ErrProtocol
	}
	return out, nil
}

func (c *Client) ImeSuppress(ctx context.Context, on bool) error {
	return c.Call(ctx, "ime.suppress", map[string]bool{"on": on}, nil)
}
