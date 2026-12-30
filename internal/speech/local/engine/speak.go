package engine

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/speech/local"
)

const (
	maxLine = 64 << 10
	// maxSpoken is ten minutes at 48 kHz.
	maxSpoken = 10 * 60 * 48000 * 2
	maxPiece  = 16 << 20
)

type say struct {
	Text     string   `json:"text"`
	Voice    string   `json:"voice,omitempty"`
	Language string   `json:"language,omitempty"`
	Prefer   []string `json:"prefer,omitempty"`
}

type spokenHead struct {
	Language string `json:"language"`
	Voice    string `json:"voice"`
	Rate     int    `json:"rate"`
	Error    string `json:"error"`
	Message  string `json:"message"`
}

func (h spokenHead) err() error {
	if h.Error == "" {
		return nil
	}
	return fmt.Errorf("%w: %s: %.200q", refused(h.Error), h.Error, h.Message)
}

func line(r *bufio.Reader) (h spokenHead, err error) {
	b, err := r.ReadSlice('\n')
	if err != nil {
		return h, err
	}
	if json.Unmarshal(b, &h) != nil {
		return h, ai.ErrAnswer
	}
	return h, h.err()
}

// speak has a text read aloud and gives the samples, the language it was read in and how many samples a second has.
func (p *program) speak(ctx context.Context, q say) (pcm []int16, language string, rate int, err error) {
	b, err := json.Marshal(q)
	if err != nil {
		return nil, "", 0, err
	}
	if b = append(b, '\n'); len(b) > maxLine {
		return nil, "", 0, ai.ErrTooLarge
	}
	err = p.talk(ctx, speakSocket, func(c net.Conn) error {
		pcm = nil
		if _, err := c.Write(b); err != nil {
			return hung(err)
		}
		r := bufio.NewReaderSize(c, maxLine)
		h, err := line(r)
		if err != nil {
			return hung(err)
		}
		if h.Rate < 8000 || h.Rate > 48000 {
			return ai.ErrAnswer
		}
		rate, language = h.Rate, local.Code(h.Language)
		for {
			var head [4]byte
			if _, err := io.ReadFull(r, head[:]); err != nil {
				return hung(err)
			}
			n := binary.LittleEndian.Uint32(head[:])
			if n == 0 {
				_, err := line(r)
				return err
			}
			if n > maxPiece || n%2 != 0 || 2*len(pcm)+int(n) > maxSpoken {
				return ai.ErrAnswer
			}
			piece := make([]byte, n)
			if _, err := io.ReadFull(r, piece); err != nil {
				return hung(err)
			}
			for i := 0; i < len(piece); i += 2 {
				pcm = append(pcm, int16(binary.LittleEndian.Uint16(piece[i:])))
			}
		}
	})
	return pcm, language, rate, err
}
