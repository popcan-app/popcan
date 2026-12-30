package speech

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/speech/hear"
)

const (
	// readAhead is how many sentences are made before the ones before them were played.
	readAhead = 2
	// maxRead is the longest message with a text, soundWait how long a sentence may take on the line, and playWait how long a
	// page may play nothing.
	maxRead   = 1 << 20
	soundWait = time.Minute
	playWait  = 5 * time.Minute
)

var errIdle = errors.New("speech: nothing is played")

// ReadIn is a message of the page that has an answer read aloud: start once, then played for each sentence that was heard.
type ReadIn struct {
	Type string `json:"type"`
	Text string `json:"text"`
	// From is the number of the first sentence wanted, 1 when absent. After a broken line the page asks for the next one, with the
	// sentences it has and did not play yet and the language of the last one.
	From     int    `json:"from"`
	Waiting  int    `json:"waiting"`
	Language string `json:"language"`
}

// ReadOut is a message to the page. The sound of a sentence follows it in a binary message.
type ReadOut struct {
	Type     string `json:"type"`
	N        int    `json:"n,omitempty"`
	Of       int    `json:"of,omitempty"`
	Mime     string `json:"mime,omitempty"`
	Language string `json:"language,omitempty"`
	Code     string `json:"code,omitempty"`
}

// read makes the sentences from in.From on and gives each to send, at most readAhead that were not played. A sentence the voice
// cannot read is left out, two in a row end it.
func (s *Service) read(ctx context.Context, in ReadIn, played <-chan struct{}, send func(ReadOut, []byte) error) error {
	parts := s.aloud(in.Text)
	waiting := min(max(in.Waiting, 0), readAhead)
	language, refused := in.Language, false
	for n := max(in.From, 1); n <= len(parts); n++ {
		for waiting >= readAhead {
			select {
			case <-played:
				waiting--
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(playWait):
				return errIdle
			}
		}
		a, err := s.sentence(ctx, parts[n-1], language)
		mime := audioTypes[a.Format]
		if err == nil && mime == "" {
			err = ErrRefused
		}
		if errors.Is(err, ErrRefused) && !refused && len(parts) > 1 {
			refused = true
			continue
		}
		if err != nil {
			return err
		}
		refused = false
		if a.Language != "" {
			language = a.Language
		}
		if err := send(ReadOut{Type: "sentence", N: n, Of: len(parts), Mime: mime, Language: language}, a.Data); err != nil {
			return err
		}
		waiting++
	}
	return nil
}

func (s *Service) sentence(ctx context.Context, text, after string) (ai.Audio, error) {
	ctx, cancel := context.WithTimeout(ctx, speakWait)
	defer cancel()
	out, _, err := s.d.AI.Speak(ctx, ai.Caller{Popcan: caller, Consent: s.consent}, ai.SpeechCall{Text: text, After: after})
	return out, mapErr(err)
}

// readAloud is the socket. A page that closes it ends the work: the sentence that is being made is the last.
func readAloud(w http.ResponseWriter, r *http.Request, v *Service) {
	if p, ok := api.PrincipalFrom(r.Context()); !ok || p.Kind != "owner" {
		http.Error(w, "voice is for the owner's panel session", http.StatusForbidden)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(maxRead)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	write := func(o ReadOut, sound []byte) error {
		wctx, cancel := context.WithTimeout(ctx, soundWait)
		defer cancel()
		b, err := json.Marshal(o)
		if err != nil {
			return err
		}
		if err := ws.Write(wctx, websocket.MessageText, b); err != nil || sound == nil {
			return err
		}
		return ws.Write(wctx, websocket.MessageBinary, sound)
	}
	end := func(err error) {
		o := ReadOut{Type: "end"}
		if err != nil {
			o = ReadOut{Type: "error", Code: hear.Code(err)}
		}
		if write(o, nil) == nil {
			_ = ws.Close(websocket.StatusNormalClosure, "")
		}
	}
	first, stop := context.WithTimeout(ctx, writeWait)
	in, ok := readIn(first, ws)
	stop()
	if !ok || in.Type != "start" {
		_ = write(ReadOut{Type: "error", Code: "bad_input"}, nil)
		return
	}
	played := make(chan struct{}, readAhead)
	go func() {
		defer cancel()
		for {
			m, ok := readIn(ctx, ws)
			if !ok || m.Type != "played" {
				return
			}
			select {
			case played <- struct{}{}:
			default:
			}
		}
	}()
	err = v.read(ctx, in, played, write)
	// A page that plays on after a long rest asks for the next sentence anew.
	if ctx.Err() == nil && !errors.Is(err, errIdle) {
		end(err)
	}
}

func readIn(ctx context.Context, ws *websocket.Conn) (m ReadIn, ok bool) {
	typ, b, err := ws.Read(ctx)
	return m, err == nil && typ == websocket.MessageText && json.Unmarshal(b, &m) == nil
}
