package calls

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/page"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/voice"
)

const (
	peakBars  = 96
	maxBuffer = 10 * voice.FrameSamples
)

type recorder struct {
	mu   sync.Mutex
	kind string
	// sides is 2 when each side gets a channel of its own.
	sides int64
	path  string
	f     *os.File
	wav   *audio.WAV
	peaks *audio.Peaks
	// apart are the peaks of the other side and of the owner's.
	apart [2]*audio.Peaks
	buf   [2][]int16
	err   error
}

func validID(id string) bool {
	if !strings.HasPrefix(id, "tc_") || len(id) > 64 {
		return false
	}
	for _, r := range id[3:] {
		if !voice.ValidToken(string(r), 1) || strings.ContainsRune(".!~*'()+%", r) {
			return false
		}
	}
	return true
}

func (s *Service) mediaPath(id string) string {
	return filepath.Join(s.dir, id+".wav")
}

func (s *Service) newRecorder(id, kind string, limit time.Duration, apart bool) *recorder {
	r := &recorder{kind: kind, sides: 1}
	if apart {
		r.sides = 2
	}
	max := int64(limit / time.Second * voice.SampleRate)
	r.peaks = audio.NewPeaks(peakBars)
	r.apart = [2]*audio.Peaks{audio.NewPeaks(peakBars), audio.NewPeaks(peakBars)}
	if s.dir == "" || !validID(id) {
		r.err = ErrInvalid
		return r
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		r.err = err
		return r
	}
	path := s.mediaPath(id)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		r.err = err
		return r
	}
	r.f, r.path = f, path
	if apart {
		r.wav, r.err = audio.NewStereoWAV(f, 2*max)
	} else {
		r.wav, r.err = audio.NewWAV(f, max)
	}
	return r
}

func (r *recorder) add(side int, pcm []int16) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil || r.f == nil {
		return
	}
	r.buf[side] = append(r.buf[side], pcm...)
	other := 1 - side
	for len(r.buf[side]) >= voice.FrameSamples && (len(r.buf[other]) >= voice.FrameSamples || len(r.buf[side]) > maxBuffer || r.kind == "voicemail") {
		a := r.buf[side][:voice.FrameSamples]
		var b []int16
		if len(r.buf[other]) >= voice.FrameSamples {
			b = r.buf[other][:voice.FrameSamples]
			r.buf[other] = r.buf[other][voice.FrameSamples:]
		}
		r.buf[side] = r.buf[side][voice.FrameSamples:]
		mixed := audio.Mix(a, b)
		r.peaks.Add(mixed)
		if r.sides == 2 {
			if side == 1 {
				a, b = b, a
			}
			mixed = interleave(a, b)
			for i, pcm := range [2][]int16{a, b} {
				if pcm == nil {
					pcm = make([]int16, voice.FrameSamples)
				}
				r.apart[i].Add(pcm)
			}
		}
		r.err = r.wav.Write(mixed)
	}
	r.buf[side] = append([]int16(nil), r.buf[side]...)
	r.buf[other] = append([]int16(nil), r.buf[other]...)
}

// interleave puts the other side on the left and the owner's on the right; a side without a frame is silent.
func interleave(left, right []int16) []int16 {
	out := make([]int16, 2*voice.FrameSamples)
	for i := range voice.FrameSamples {
		if i < len(left) {
			out[2*i] = left[i]
		}
		if i < len(right) {
			out[2*i+1] = right[i]
		}
	}
	return out
}

func (r *recorder) full() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return errors.Is(r.err, audio.ErrTooLong)
}

func (r *recorder) samples() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.wav == nil {
		return 0
	}
	return r.wav.Samples() / r.sides
}

func (r *recorder) close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return r.err
	}
	err := r.wav.Close()
	if cerr := r.f.Close(); err == nil {
		err = cerr
	}
	r.f = nil
	return err
}

func (r *recorder) discard() {
	_ = r.close()
	if r.path != "" {
		_ = os.Remove(r.path)
	}
}

func (s *Service) saveMedia(ctx context.Context, id string, r *recorder) {
	if err := r.close(); err != nil && !errors.Is(err, audio.ErrTooLong) {
		r.discard()
		s.log.Warn("call audio not saved", "call", id)
		return
	}
	n := r.samples()
	if n == 0 {
		r.discard()
		return
	}
	peaks, _ := json.Marshal(r.peaks.Values())
	apart := ""
	if r.sides == 2 {
		b, _ := json.Marshal([2][]float64{r.apart[0].Values(), r.apart[1].Values()})
		apart = string(b)
	}
	write := s.transcribing(ctx)
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		kept, err := q.CallLogSetMedia(ctx, db.CallLogSetMediaParams{Media: r.kind, MediaSeconds: (n + voice.SampleRate - 1) / voice.SampleRate, MediaBytes: 44 + n*2*r.sides, MediaSides: r.sides, Peaks: string(peaks), SidePeaks: apart, ID: id})
		if err == nil && kept == 0 {
			err = ErrNotFound
		}
		if err != nil || !write {
			return err
		}
		return q.TranscriptAsk(ctx, db.TranscriptAskParams{CallID: id, At: s.now().Unix()})
	})
	if err != nil {
		r.discard()
		return
	}
	s.kickTranscripts()
	s.log.Info("call audio saved", "call", id, "kind", r.kind, "seconds", n/voice.SampleRate)
}

type CallMedia struct {
	Kind    string    `json:"kind" enum:"recording,voicemail"`
	Seconds int       `json:"seconds"`
	Peaks   []float64 `json:"peaks"`
	Heard   bool      `json:"heard"`
	Sides   int       `json:"sides" doc:"2 when each side can be played alone"`
	Them    []float64 `json:"them,omitempty" doc:"The peaks of the other side alone"`
	You     []float64 `json:"you,omitempty" doc:"The peaks of your side alone"`
	// StartMissed means that the other side spoke before the recording was allowed to start.
	StartMissed bool `json:"startMissed,omitempty" doc:"The other side spoke before the recording started"`
}

type CallRecord struct {
	ID            string     `json:"id"`
	Line          string     `json:"line"`
	Peer          string     `json:"peer"`
	Name          string     `json:"name,omitempty"`
	Direction     string     `json:"direction" enum:"in,out"`
	Status        string     `json:"status" enum:"ringing,answered,completed,missed,busy,failed,blocked,voicemail"`
	Duration      int        `json:"duration"`
	At            int64      `json:"at"`
	Source        string     `json:"source" enum:"provider,popcan"`
	HandledBy     string     `json:"handledBy,omitempty" enum:"panel,voicemail,agent"`
	BlockedReason string     `json:"blockedReason,omitempty" enum:"blocked,spam"`
	Reason        string     `json:"reason,omitempty" enum:"hangup,remote,declined,missed,voicemail,cancelled,busy,rejected,unanswered,lost,silent,limit,signedout,failed,certificate,encryption,forbidden,notfound,unreachable" doc:"Why a call through Popcan ended. Of a missed one, cancelled means that the caller hung up and unanswered that it rang until the end; the last five say why the SIP server did not take a dialled one"`
	Blocked       bool       `json:"blocked"`
	Media         *CallMedia `json:"media,omitempty"`

	Waited bool      `json:"waited,omitempty" doc:"It came to a wait for a code; the code may be in its number or its words"`
	Task   *CallTask `json:"task,omitempty" doc:"The task its code was given to"`
	Unseen bool      `json:"unseen,omitempty" doc:"A missed call or voicemail the owner has not seen"`

	Notice string `json:"notice,omitempty" enum:"played,failed" doc:"Whether the other side was told that the call is recorded"`

	Transcript *TranscriptBrief `json:"transcript,omitempty"`
}

type CallPage struct {
	Items []CallRecord `json:"items"`
	Next  string       `json:"next,omitempty"`
}

type ListInput struct {
	Cursor string
	Limit  int
	Filter string
	Peer   string
	// Query looks in numbers, contact names and transcripts.
	Query string
	// Waited lists calls that came to a wait too; their numbers may be codes.
	Waited bool
}

func (s *Service) toCall(r db.TelCall, names map[string]string, blocked map[string]bool) CallRecord {
	name, _ := nameOf(names, r.Peer)
	c := CallRecord{
		ID: r.ID, Line: r.LineID, Peer: r.Peer, Name: name, Direction: r.Direction, Status: r.Status, Duration: int(r.Duration),
		At: r.At, Source: r.Source, HandledBy: r.HandledBy, BlockedReason: r.BlockedReason, Reason: r.Reason, Blocked: blocked[r.Peer] || blocked[telephony.Normalize(r.Peer)], Notice: r.Notice,
	}
	c.Waited = r.Wait != ""
	c.Unseen = r.Seen == 0 && !c.Waited && r.Direction == "in" && (r.Status == "missed" || r.Status == "voicemail")
	if r.TaskTitle != "" {
		c.Task = &CallTask{Chat: r.Task, Title: r.TaskTitle}
	}
	if r.Media != "" {
		m := &CallMedia{Kind: r.Media, Seconds: int(r.MediaSeconds), Peaks: []float64{}, Heard: r.Heard == 1, Sides: int(r.MediaSides), StartMissed: r.StartMissed == 1}
		if len(r.Peaks) < 16<<10 {
			_ = json.Unmarshal([]byte(r.Peaks), &m.Peaks)
		}
		var apart [2][]float64
		if r.SidePeaks != "" && len(r.SidePeaks) < 32<<10 && json.Unmarshal([]byte(r.SidePeaks), &apart) == nil {
			m.Them, m.You = apart[0], apart[1]
		}
		c.Media = m
	}
	return c
}

func (s *Service) blockedSet(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	if b, err := s.st.Q.TelBlockedList(ctx); err == nil {
		for _, n := range b {
			out[n] = true
		}
	}
	return out
}

func (s *Service) List(ctx context.Context, in ListInput) (CallPage, error) {
	switch in.Filter {
	case "", "all":
		in.Filter = ""
	case "missed", "blocked", "agent", "voicemail":
	default:
		return CallPage{}, ErrInvalid
	}
	limit := page.Limit(in.Limit)
	var at int64
	var id string
	if in.Cursor != "" {
		c, ok := page.Parse(in.Cursor)
		if !ok {
			return CallPage{}, ErrInvalid
		}
		at, id = c.At, c.ID
	}
	if !textcap.Valid(in.Query, MaxQuery) {
		return CallPage{}, ErrInvalid
	}
	names := s.names(ctx)
	needle := fold(strings.TrimSpace(in.Query))
	rows, err := s.st.Q.CallLogPage(ctx, db.CallLogPageParams{
		BeforeAt: at, BeforeID: id, Peer: in.Peer, Filter: in.Filter, Lim: int64(limit + 1), Waited: b2i(in.Waited),
		Needle: needle, Digits: digitsOf(needle), Peers: peersNamed(names, needle),
	})
	if err != nil {
		return CallPage{}, err
	}
	written := s.briefs(ctx, rows, needle)
	blocked := s.blockedSet(ctx)
	out := CallPage{Items: make([]CallRecord, 0, min(len(rows), limit))}
	for i, r := range rows {
		if i == limit {
			out.Next = page.Cursor{At: r.At, ID: r.ID}.String()
			break
		}
		c := s.toCall(r, names, blocked)
		c.Transcript = written[r.ID]
		out.Items = append(out.Items, c)
	}
	return out, nil
}

func (s *Service) Heard(ctx context.Context, id string) error {
	var n int64
	err := s.st.Tx(ctx, func(q *db.Queries) (err error) {
		if n, err = q.CallLogSetHeard(ctx, id); err != nil {
			return err
		}
		return inbox.CloseEvents(ctx, q, "", s.now())
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	if s.find(id) != nil {
		return ErrBusy
	}
	defer s.stopWriting(id)
	var n int64
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		if err := q.TelGoneCall(ctx, db.TelGoneCallParams{At: s.now().Unix(), ID: id}); err != nil {
			return err
		}
		var err error
		if n, err = q.CallLogDelete(ctx, id); err != nil {
			return err
		}
		return s.forgetTraces(ctx, q)
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	s.removeMedia(id)
	return nil
}

func (s *Service) Audio(ctx context.Context, id string) (*os.File, int64, error) {
	if !validID(id) || s.dir == "" {
		return nil, 0, ErrNotFound
	}
	r, err := s.st.Q.CallLogGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || err == nil && r.Media == "" {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	f, err := os.Open(s.mediaPath(id))
	if err != nil {
		return nil, 0, ErrNotFound
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, ErrNotFound
	}
	return f, st.Size(), nil
}

func (s *Service) removeMedia(id string) {
	if !validID(id) || s.dir == "" {
		return
	}
	if err := os.Remove(s.mediaPath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.Warn("call audio not removed, trying again later", "call", id)
	}
}

func (s *Service) dropMedia(ctx context.Context, id string) error {
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		if err := q.TranscriptDelete(ctx, id); err != nil {
			return err
		}
		return q.CallLogDropMedia(ctx, id)
	})
	if err != nil {
		return err
	}
	s.stopWriting(id)
	s.removeMedia(id)
	return nil
}

// Sweep removes audio files no call in the log has any more: their line or call was deleted, removing them failed
// before, or the server stopped in the middle of a recording.
func (s *Service) Sweep(ctx context.Context) {
	if s.dir == "" {
		return
	}
	files, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	for _, f := range files {
		id, ok := strings.CutSuffix(f.Name(), ".wav")
		if !ok || !validID(id) || !f.Type().IsRegular() {
			continue
		}
		// A call leaves the live ones only after its recording is in the log, so it is looked up there first.
		if s.find(id) != nil {
			continue
		}
		r, err := s.st.Q.CallLogGet(ctx, id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) || err == nil && r.Media != "" {
			continue
		}
		s.stopWriting(id)
		s.removeMedia(id)
	}
}

func (s *Service) Prune(ctx context.Context) {
	for range 50 {
		ids, err := s.st.Q.CallLogMediaWaited(ctx, s.now().Add(-waitedKeep).Unix())
		if err != nil || len(ids) == 0 {
			break
		}
		for _, id := range ids {
			if s.dropMedia(ctx, id) != nil {
				return
			}
		}
	}
	keep := time.Duration(atoiDefault(s.setting(ctx, KeyKeepDays), 30)) * 24 * time.Hour
	cut := s.now().Add(-keep).Unix()
	for range 50 {
		rows, err := s.st.Q.CallLogMediaOldest(ctx)
		if err != nil || len(rows) == 0 {
			return
		}
		total, _ := s.st.Q.CallLogMediaBytes(ctx)
		dropped := false
		for _, r := range rows {
			if r.At >= cut && total <= s.maxStorage {
				return
			}
			if s.dropMedia(ctx, r.ID) != nil {
				return
			}
			total -= r.MediaBytes
			dropped = true
		}
		if !dropped {
			return
		}
	}
}
