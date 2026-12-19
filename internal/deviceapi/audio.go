package deviceapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"time"
)

const (
	AudioOpus      = "opus"
	AudioPCM       = "pcm"
	MaxAudioPacket = 64 << 10
	maxAudioAnswer = 8 << 10
	audioOpenWait  = 10 * time.Second
)

type AudioRequest struct {
	Format     string `json:"format"`
	SampleRate int    `json:"sampleRate,omitempty"`
	Channels   int    `json:"channels,omitempty"`
	Bitrate    int    `json:"bitrate,omitempty"`
}

type AudioHeader struct {
	Format     string `json:"format"`
	SampleRate int    `json:"sampleRate"`
	Channels   int    `json:"channels"`
	Bitrate    int    `json:"bitrate,omitempty"`
	Framing    string `json:"framing,omitempty"`
	PreSkip    int    `json:"preSkip,omitempty"`
	OpusHead   []byte `json:"opusHead,omitempty"`
}

type AudioPacket struct {
	PTS  time.Duration
	Data []byte
}

type Audio struct {
	Header AudioHeader
	conn   net.Conn
	r      *bufio.Reader
}

func (q AudioRequest) Validate() error {
	if q.Format != AudioOpus && q.Format != AudioPCM {
		return ErrInvalid
	}
	switch q.SampleRate {
	case 0, 8000, 12000, 16000, 24000, 48000:
	default:
		return ErrInvalid
	}
	if q.Channels < 0 || q.Channels > 2 || q.Bitrate < 0 || q.Bitrate > 512_000 {
		return ErrInvalid
	}
	return nil
}

func DecodeAudioHeader(line []byte, format string) (AudioHeader, error) {
	if len(line) > maxAudioAnswer {
		return AudioHeader{}, ErrTooLarge
	}
	var a struct {
		OK    bool            `json:"ok"`
		Error json.RawMessage `json:"error"`
		AudioHeader
	}
	if json.Unmarshal(bytes.TrimRight(line, "\r\n"), &a) != nil {
		return AudioHeader{}, ErrProtocol
	}
	if !a.OK {
		var e struct {
			Code string `json:"code"`
		}
		if json.Unmarshal(a.Error, &e) == nil && e.Code == "busy" {
			return AudioHeader{}, &Error{Code: "busy"}
		}
		return AudioHeader{}, ErrRefused
	}
	h := a.AudioHeader
	bad := h.Format != format || h.SampleRate <= 0 || h.SampleRate > 48000 || h.Channels < 1 || h.Channels > 2
	if h.Format == AudioOpus && (h.Framing != "length-pts" || len(h.OpusHead) < 19 || len(h.OpusHead) > 1024 || string(h.OpusHead[:8]) != "OpusHead") {
		bad = true
	}
	if bad {
		return AudioHeader{}, ErrProtocol
	}
	return h, nil
}

func OpenAudio(ctx context.Context, conn net.Conn, req AudioRequest) (*Audio, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(audioOpenWait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	head, _ := json.Marshal(req)
	if _, err := conn.Write(append(head, '\n')); err != nil {
		return nil, ErrClosed
	}
	r := bufio.NewReaderSize(conn, 64<<10)
	line, err := readLine(r, maxAudioAnswer)
	if err != nil {
		if errors.Is(err, ErrTooLarge) || errors.Is(err, ErrProtocol) {
			return nil, err
		}
		return nil, ErrClosed
	}
	h, err := DecodeAudioHeader(line, req.Format)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return &Audio{Header: h, conn: conn, r: r}, nil
}

func ReadAudioPacket(r io.Reader) (AudioPacket, error) {
	var hdr [12]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return AudioPacket{}, ErrClosed
	}
	n := binary.BigEndian.Uint32(hdr[:4])
	if n == 0 || n > MaxAudioPacket {
		return AudioPacket{}, ErrProtocol
	}
	pts := int64(binary.BigEndian.Uint64(hdr[4:]))
	if pts < 0 {
		return AudioPacket{}, ErrProtocol
	}
	p := AudioPacket{PTS: time.Duration(pts) * time.Microsecond, Data: make([]byte, n)}
	if _, err := io.ReadFull(r, p.Data); err != nil {
		return AudioPacket{}, ErrClosed
	}
	return p, nil
}

func (a *Audio) Next() (AudioPacket, error) {
	if a.Header.Format != AudioOpus {
		return AudioPacket{}, ErrInvalid
	}
	return ReadAudioPacket(a.r)
}

// Read reads raw samples of a pcm stream.
func (a *Audio) Read(p []byte) (int, error) {
	if a.Header.Format != AudioPCM {
		return 0, ErrInvalid
	}
	n, err := a.r.Read(p)
	if err != nil {
		return n, ErrClosed
	}
	return n, nil
}

func (a *Audio) Close() error { return a.conn.Close() }
