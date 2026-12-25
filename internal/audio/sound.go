package audio

import (
	"encoding/binary"
	"io"
)

// Sound reads a file of WAV, mono or with a side per channel, piece by piece.
type Sound struct {
	r        io.ReaderAt
	Channels int
	// Frames is the length in samples of one channel.
	Frames int64
}

// Open reads the header. A file shorter than its header says has the length it really has.
func Open(r io.ReaderAt, size int64) (*Sound, error) {
	h := make([]byte, wavHeader)
	if n, err := r.ReadAt(h, 0); n < wavHeader {
		_ = err
		return nil, ErrFormat
	}
	s := &Sound{r: r, Channels: 1}
	if checkHeader(h, 2) {
		s.Channels = 2
	} else if !checkHeader(h, 1) {
		return nil, ErrFormat
	}
	s.Frames = min(int64(binary.LittleEndian.Uint32(h[40:])), max(size-wavHeader, 0)) / int64(2*s.Channels)
	return s, nil
}

// Read gives n samples of one channel from a place on; fewer at the end.
func (s *Sound) Read(channel int, from, n int64) ([]int16, error) {
	from = max(from, 0)
	n = min(n, s.Frames-from)
	if channel < 0 || channel >= s.Channels || n <= 0 {
		return nil, nil
	}
	step := 2 * s.Channels
	raw := make([]byte, n*int64(step))
	if got, err := s.r.ReadAt(raw, wavHeader+from*int64(step)); got < len(raw) {
		return nil, err
	}
	out := make([]int16, n)
	for i := range out {
		out[i] = int16(binary.LittleEndian.Uint16(raw[i*step+2*channel:]))
	}
	return out, nil
}

// Levels is how loud each FrameSamples of a channel is.
func (s *Sound) Levels(channel int) ([]int32, error) {
	const chunk = 500 * FrameSamples
	out := make([]int32, 0, s.Frames/FrameSamples+1)
	for at := int64(0); at < s.Frames; at += chunk {
		pcm, err := s.Read(channel, at, chunk)
		if err != nil {
			return nil, err
		}
		for len(pcm) > 0 {
			n := min(FrameSamples, len(pcm))
			out = append(out, Level(pcm[:n]))
			pcm = pcm[n:]
		}
	}
	return out, nil
}

// Mono is the file as one channel, both sides mixed, for a player.
func (s *Sound) Mono() (io.ReaderAt, int64) { return mono{s, mixedSides}, wavHeader + s.Frames*2 }

// Side is one channel as a file of its own; a channel the file does not have is empty.
func (s *Sound) Side(channel int) (io.ReaderAt, int64) {
	if channel < 0 || channel >= s.Channels {
		s = &Sound{r: s.r, Channels: s.Channels}
	}
	return mono{s, channel}, wavHeader + s.Frames*2
}

const mixedSides = -1

type mono struct {
	s       *Sound
	channel int
}

func (m mono) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, ErrFormat
	}
	done := 0
	if off < wavHeader {
		done = copy(p, header(1, m.s.Frames)[off:])
		off += int64(done)
	}
	for done < len(p) {
		at, skip := (off-wavHeader)/2, int((off-wavHeader)%2)
		n := min(int64(len(p)-done+skip+1)/2, 8*SampleRate)
		mixed, err := m.s.Read(max(m.channel, 0), at, n)
		if err != nil {
			return done, err
		}
		if len(mixed) == 0 {
			return done, io.EOF
		}
		if m.s.Channels == 2 && m.channel == mixedSides {
			right, err := m.s.Read(1, at, n)
			if err != nil {
				return done, err
			}
			mixed = Mix(mixed, right)
		}
		raw := make([]byte, 0, 2*len(mixed))
		for _, v := range mixed {
			raw = binary.LittleEndian.AppendUint16(raw, uint16(v))
		}
		c := copy(p[done:], raw[skip:])
		done += c
		off += int64(c)
	}
	return done, nil
}
