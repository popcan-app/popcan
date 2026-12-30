package hear

import (
	"context"

	wire "github.com/popcan-app/contracts/speech"
)

const (
	// CaptionEndMs and CaptionMaxMs keep captions close behind the sound: a pause of half a second ends a line, and a
	// voice that never pauses is cut every 8 seconds.
	CaptionEndMs = wire.CaptionEndMs
	CaptionMaxMs = wire.CaptionMaxMs
)

// Out is one message about captions.
type Out struct {
	Type          string `json:"type"`
	ID            int64  `json:"id,omitempty"`
	Text          string `json:"text,omitempty"`
	Code          string `json:"code,omitempty"`
	Rate          int    `json:"rate,omitempty"`
	EndOfSpeechMs int    `json:"endOfSpeechMs,omitempty"`
	// App names the app on the phone's screen when a caption was heard: a guess at where the sound came from.
	App string `json:"app,omitempty"`
}

// Captions listens to a stream of sound that never stops and writes down each phrase in it.
type Captions struct {
	*writer
	t    Transcriber
	send func(Out)
	ep   Endpointer
	id   int64
}

// NewCaptions starts to listen at once; Close ends it. send is called from two goroutines and has to be safe for that.
func NewCaptions(ctx context.Context, t Transcriber, send func(Out)) *Captions {
	c := &Captions{t: t, send: send, ep: Endpointer{EndMs: CaptionEndMs, MaxMs: CaptionMaxMs}}
	c.writer = newWriter(ctx, func(id int64, text string, err error) {
		switch {
		case err != nil:
			send(Out{Type: "error", ID: id, Code: Code(err)})
		case text == "":
			send(Out{Type: "nothing", ID: id})
		default:
			send(Out{Type: "transcript", ID: id, Text: text})
		}
	})
	send(Out{Type: "ready", Rate: Rate, EndOfSpeechMs: CaptionEndMs})
	return c
}

// Reset forgets the phrase that is being said. Those that ended before are still written down.
func (c *Captions) Reset() { c.ep.Reset() }

// Audio takes 16 kHz mono PCM, signed 16-bit little-endian, at most a second.
func (c *Captions) Audio(b []byte) {
	pcm, ok := samples(b)
	if !ok {
		c.send(Out{Type: "error", Code: string(wire.CodeBadInput)})
		return
	}
	r := c.ep.Push(pcm)
	if r.Started {
		c.send(Out{Type: "speech"})
	}
	for _, p := range r.Ended {
		c.id++
		c.send(Out{Type: "heard", ID: c.id})
		if !c.add(job{id: c.id, pcm: p, t: c.t}) {
			c.send(Out{Type: "error", ID: c.id, Code: string(wire.CodeBusy)})
		}
	}
}
