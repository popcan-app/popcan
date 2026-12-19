package deviceapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"time"
)

const (
	FeatureMicrophone = "microphone"
	MicrophoneRate    = 48000
	// MaxMicrophoneChunk is the most sound one write carries: half a second of mono PCM16 at 48 kHz.
	MaxMicrophoneChunk = MicrophoneRate
	microphoneWait     = 10 * time.Second
	microphoneWrite    = 2 * time.Second
)

// Microphone is the sound the device's apps record, fed through @popcan.microphone: raw PCM16 little-endian, 48 kHz,
// mono, at real-time pace. One stream at a time; a new one replaces the old.
type Microphone struct {
	conn net.Conn
}

func OpenMicrophone(ctx context.Context, conn net.Conn) (*Microphone, error) {
	deadline := time.Now().Add(microphoneWait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	head, _ := json.Marshal(map[string]any{"format": "s16le", "rate": MicrophoneRate, "channels": 1})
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
	return &Microphone{conn: conn}, nil
}

// Write sends one chunk of sound: whole samples, at most MaxMicrophoneChunk bytes.
func (m *Microphone) Write(pcm []byte) error {
	if len(pcm) == 0 || len(pcm)%2 != 0 || len(pcm) > MaxMicrophoneChunk {
		return ErrInvalid
	}
	_ = m.conn.SetWriteDeadline(time.Now().Add(microphoneWrite))
	if _, err := m.conn.Write(pcm); err != nil {
		return ErrClosed
	}
	return nil
}

func (m *Microphone) Close() error { return m.conn.Close() }
