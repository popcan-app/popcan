package calls

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// The values of calls.transcribe. Local stops by itself when the model moves off the home network.
	TranscribeOff   = "off"
	TranscribeLocal = "local"
	TranscribeAny   = "any"

	StateWaiting = "waiting"
	StateWriting = "writing"
	StateDone    = "done"
	StateSilent  = "silent"
	StateFailed  = "failed"

	partSaid    = "said"
	partQuiet   = "quiet"
	partMissing = "missing"

	MaxQuery = 100

	recheck     = 5 * time.Minute
	giveUpAfter = 7 * 24 * time.Hour
)

var retries = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}

// Listener turns a recording into text; ai.Service is one.
type Listener interface {
	Transcribe(ctx context.Context, c ai.Caller, r ai.AudioCall) (string, int64, error)
}

// Written says that a transcript is ready. It never carries the text.
type Written struct {
	Call string
	Line string
	Kind string
}

type TranscriptBrief struct {
	State   string `json:"state" enum:"waiting,writing,done,silent,failed"`
	Problem string `json:"problem,omitempty" enum:"unset,consent,key,budget,busy,provider,rejected,refused,gone,tooLong,off" doc:"Why it waits or failed"`
	Excerpt string `json:"excerpt,omitempty" doc:"The beginning, or the place a search found. Untrusted: callers say it and a model writes it down"`
	More    bool   `json:"more" doc:"There is more text than the excerpt"`
}

type TranscriptPart struct {
	Side    string `json:"side" enum:"them,you,both" doc:"you is the owner's side of the line; both when the recording has one channel"`
	From    int64  `json:"from" doc:"Seconds from the start of the recording"`
	To      int64  `json:"to"`
	Text    string `json:"text"`
	Missing bool   `json:"missing,omitempty" doc:"The model refused this part"`
}

type CallTranscript struct {
	Call    string           `json:"call"`
	State   string           `json:"state" enum:"waiting,writing,done,silent,failed"`
	Problem string           `json:"problem,omitempty" enum:"unset,consent,key,budget,busy,provider,rejected,refused,gone,tooLong,off"`
	Updated int64            `json:"updated"`
	Parts   []TranscriptPart `json:"parts" doc:"Untrusted text: callers say it and a model writes it down"`
}

type job struct {
	mu       sync.Mutex
	listener Listener
	call     string
	cancel   context.CancelFunc
}

// SetListener hands over the model router, which starts after the calls.
func (s *Service) SetListener(l Listener) {
	s.job.mu.Lock()
	s.job.listener = l
	s.job.mu.Unlock()
	s.kickTranscripts()
}

func (s *Service) listener() Listener {
	s.job.mu.Lock()
	defer s.job.mu.Unlock()
	return s.job.listener
}

func (s *Service) transcribing(ctx context.Context) bool {
	m := s.setting(ctx, KeyTranscribe)
	return m == TranscribeLocal || m == TranscribeAny
}

// mayHear is the consent for recordings. It is asked right before each one leaves.
func (s *Service) mayHear(ctx context.Context, local bool) bool {
	switch s.setting(ctx, KeyTranscribe) {
	case TranscribeAny:
		return true
	case TranscribeLocal:
		return local
	}
	return false
}

func (s *Service) kickTranscripts() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// TranscriptsChanged takes a changed setting in at once: the switch, a model, a key or the budget.
func (s *Service) TranscriptsChanged(ctx context.Context) {
	if !s.transcribing(ctx) {
		s.stopWriting("")
	} else {
		_ = s.st.Q.TranscriptHurry(ctx)
	}
	s.kickTranscripts()
}

// stopWriting ends the request about a call, or about any with "".
func (s *Service) stopWriting(call string) {
	s.job.mu.Lock()
	defer s.job.mu.Unlock()
	if s.job.cancel != nil && (call == "" || s.job.call == call) {
		s.job.cancel()
	}
}

func (s *Service) begin(ctx context.Context, call string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	s.job.mu.Lock()
	s.job.call, s.job.cancel = call, cancel
	s.job.mu.Unlock()
	return ctx, func() {
		cancel()
		s.job.mu.Lock()
		s.job.call, s.job.cancel = "", nil
		s.job.mu.Unlock()
	}
}

func (s *Service) state(call, state string) string {
	s.job.mu.Lock()
	defer s.job.mu.Unlock()
	if state == StateWaiting && s.job.call == call {
		return StateWriting
	}
	return state
}

func (s *Service) runTranscripts(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		for s.nextTranscript(ctx) && ctx.Err() == nil {
		}
		select {
		case <-ctx.Done():
			return
		case <-s.kick:
		case <-t.C:
		}
	}
}

func (s *Service) tellWritten(ctx context.Context) {
	rows, err := s.st.Q.TranscriptUntold(ctx)
	if err != nil {
		return
	}
	for _, r := range rows {
		if r.Wait == "" {
			s.written(ctx, Written{Call: r.CallID, Line: r.LineID, Kind: r.Media})
		}
		_ = s.st.Q.TranscriptTold(ctx, r.CallID)
	}
}

// nextTranscript works on one waiting call. One at a time, so calls never crowd out skills and chats.
func (s *Service) nextTranscript(ctx context.Context) (worked bool) {
	s.tellWritten(ctx)
	if !s.transcribing(ctx) {
		_, _ = s.st.Q.TranscriptStopAll(ctx, s.now().Unix())
		return false
	}
	l := s.listener()
	if l == nil {
		return false
	}
	row, err := s.st.Q.TranscriptNext(ctx, s.now().Unix())
	if err != nil {
		return false
	}
	wctx, end := s.begin(ctx, row.CallID)
	err = s.transcribe(wctx, l, &row)
	stopped := wctx.Err() != nil
	end()
	kept := err == nil || stopped || s.putOff(ctx, row, err) == nil
	s.tellWritten(ctx)
	return kept && ctx.Err() == nil
}

var (
	errGone    = errors.New("calls: the recording is gone")
	errLong    = errors.New("calls: the recording is too long")
	errStopped = errors.New("calls: the transcript is not wanted any more")
)

func (s *Service) transcribe(ctx context.Context, l Listener, row *db.CallTranscript) error {
	if !validID(row.CallID) {
		return errGone
	}
	f, err := os.Open(s.mediaPath(row.CallID))
	if err != nil {
		return errGone
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return errGone
	}
	sound, err := audio.Open(f, st.Size())
	if err != nil {
		return errGone
	}
	if sound.Frames > int64(MaxRecording/time.Second)*audio.SampleRate {
		return errLong
	}
	if row.Planned == 0 {
		if err := s.plan(ctx, row.CallID, sound); err != nil {
			return err
		}
	}
	parts, err := s.st.Q.TranscriptParts(ctx, row.CallID)
	if err != nil {
		return err
	}
	for i, p := range parts {
		if p.State != "" {
			continue
		}
		// Nothing is sent when the answer could not be kept, or when the call was deleted meanwhile.
		if n, err := s.st.Q.TranscriptTouch(ctx, db.TranscriptTouchParams{UpdatedAt: s.now().Unix(), CallID: row.CallID}); err != nil || n == 0 {
			return cmp.Or(err, errStopped)
		}
		state, text, err := s.hear(ctx, l, sound, p)
		if err != nil {
			return err
		}
		n, err := s.st.Q.TranscriptPartSet(context.WithoutCancel(ctx), db.TranscriptPartSetParams{State: state, Text: text, CallID: p.CallID, Idx: p.Idx})
		if err != nil {
			return err
		}
		if n == 0 {
			return errStopped
		}
		parts[i].State, parts[i].Text = state, text
		row.Tries = 0
		_ = s.st.Q.TranscriptProgress(ctx, db.TranscriptProgressParams{UpdatedAt: s.now().Unix(), CallID: row.CallID})
	}
	return s.end(ctx, row.CallID, parts)
}

func (s *Service) plan(ctx context.Context, call string, sound *audio.Sound) error {
	r, err := s.st.Q.CallLogGet(ctx, call)
	if err != nil {
		return err
	}
	levels := make([][]int32, sound.Channels)
	for ch := range levels {
		// Only the other side says a code, so the owner's words stay here.
		if ch == 1 && r.Wait != "" {
			continue
		}
		if levels[ch], err = sound.Levels(ch); err != nil {
			return errGone
		}
	}
	return s.st.Tx(ctx, func(q *db.Queries) error {
		if n, err := q.TranscriptPlanned(ctx, db.TranscriptPlannedParams{UpdatedAt: s.now().Unix(), CallID: call}); err != nil || n == 0 {
			return cmp.Or(err, errStopped)
		}
		if err := q.TranscriptPartsClear(ctx, call); err != nil {
			return err
		}
		for i, t := range cutTurns(levels) {
			side := "them"
			switch {
			case sound.Channels == 1 && r.Media != "voicemail":
				side = "both"
			case t.channel == 1:
				side = "you"
			}
			if err := q.TranscriptPartInsert(ctx, db.TranscriptPartInsertParams{CallID: call, Idx: int64(i), Side: side, FromMs: int64(t.from * msPerFrame), ToMs: int64(t.to * msPerFrame)}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) hear(ctx context.Context, l Listener, sound *audio.Sound, p db.CallTranscriptPart) (state, text string, err error) {
	channel := 0
	if p.Side == "you" {
		channel = 1
	}
	from, to := p.FromMs/msPerFrame-turnEdge, p.ToMs/msPerFrame+turnEdge
	from = max(from, 0)
	pcm, err := sound.Read(channel, from*audio.FrameSamples, (to-from)*audio.FrameSamples)
	if err != nil || len(pcm) == 0 {
		return "", "", errGone
	}
	answer, _, err := l.Transcribe(ctx, ai.Caller{Popcan: "calls", Consent: s.mayHear}, ai.AudioCall{Audio: audio.Encoded(pcm)})
	switch {
	case errors.Is(err, ai.ErrRefused), errors.Is(err, ai.ErrCut), errors.Is(err, ai.ErrSecret):
		return partMissing, "", nil
	case err != nil:
		return "", "", err
	}
	text, ok := spoken(answer, int((p.ToMs-p.FromMs)/msPerFrame)+2*turnEdge)
	switch {
	case !ok:
		return partMissing, "", nil
	case text == "":
		return partQuiet, "", nil
	}
	return partSaid, text, nil
}

func fold(s string) string { return strings.ToLower(s) }

func (s *Service) end(ctx context.Context, call string, parts []db.CallTranscriptPart) error {
	var said []string
	missing := false
	for _, p := range parts {
		switch p.State {
		case partSaid:
			said = append(said, p.Text)
		case partMissing:
			missing = true
		}
	}
	text := strings.Join(said, "\n")
	out := db.TranscriptEndParams{State: StateDone, Text: text, Folded: fold(text), UpdatedAt: s.now().Unix(), CallID: call}
	switch {
	case len(said) > 0:
	case missing:
		out.State, out.Problem = StateFailed, "refused"
	default:
		out.State = StateSilent
	}
	if _, err := s.st.Q.TranscriptEnd(ctx, out); err != nil {
		return err
	}
	s.log.Info("call written down", "call", call, "state", out.State, "parts", len(parts))
	return nil
}

// problemOf names what went wrong. owner problems wait for the owner, lasting ones end it, the rest may pass.
func problemOf(err error) (problem string, owner, lasting bool) {
	for _, p := range []struct {
		err            error
		problem        string
		owner, lasting bool
	}{
		{errGone, "gone", false, true},
		{errLong, "tooLong", false, true},
		{ai.ErrAuth, "key", false, true},
		{ai.ErrRejected, "rejected", false, true},
		{ai.ErrInvalid, "rejected", false, true},
		{ai.ErrTooLarge, "rejected", false, true},
		{ai.ErrAssignment, "rejected", false, true},
		{ai.ErrExternal, "rejected", false, true},
		{ai.ErrUnset, "unset", true, false},
		{ai.ErrConsent, "consent", true, false},
		{ai.ErrKey, "key", true, false},
		{ai.ErrBudget, "budget", true, false},
		{ai.ErrBusy, "busy", false, false},
	} {
		if errors.Is(err, p.err) {
			return p.problem, p.owner, p.lasting
		}
	}
	return "provider", false, false
}

func (s *Service) putOff(ctx context.Context, row db.CallTranscript, err error) error {
	if errors.Is(err, errStopped) {
		return nil
	}
	now := s.now()
	problem, owner, lasting := problemOf(err)
	tries, wait := row.Tries, recheck
	switch {
	case owner:
		lasting = now.Sub(time.Unix(row.AskedAt, 0)) > giveUpAfter
	case !lasting && tries < int64(len(retries)):
		tries, wait = tries+1, retries[tries]
	default:
		lasting = true
	}
	if lasting {
		s.log.Warn("call not written down", "call", row.CallID, "problem", problem)
		_, err := s.st.Q.TranscriptEnd(ctx, db.TranscriptEndParams{State: StateFailed, Problem: problem, UpdatedAt: now.Unix(), CallID: row.CallID})
		return err
	}
	return s.st.Q.TranscriptLater(ctx, db.TranscriptLaterParams{Problem: problem, Tries: tries, NextAt: now.Add(wait).Unix(), UpdatedAt: now.Unix(), CallID: row.CallID})
}

// Ask writes a call down, again if it was. A failed one goes on where it stopped; a finished one starts anew.
func (s *Service) Ask(ctx context.Context, id string) error {
	if !s.transcribing(ctx) {
		return ErrOff
	}
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		r, err := q.CallLogGet(ctx, id)
		if errors.Is(err, sql.ErrNoRows) || err == nil && r.Media == "" {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		old, err := q.TranscriptGet(ctx, id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		switch old.State {
		case StateFailed:
			if err := q.TranscriptPartsReopen(ctx, id); err != nil {
				return err
			}
		case StateDone, StateSilent:
			if err := q.TranscriptClear(ctx, id); err != nil {
				return err
			}
			if err := q.TranscriptPartsClear(ctx, id); err != nil {
				return err
			}
		}
		return q.TranscriptAsk(ctx, db.TranscriptAskParams{CallID: id, At: s.now().Unix()})
	})
	if err == nil {
		s.kickTranscripts()
	}
	return err
}

func (s *Service) Transcript(ctx context.Context, id string) (CallTranscript, error) {
	row, err := s.st.Q.TranscriptGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return CallTranscript{}, ErrNotFound
	}
	if err != nil {
		return CallTranscript{}, err
	}
	parts, err := s.st.Q.TranscriptParts(ctx, id)
	if err != nil {
		return CallTranscript{}, err
	}
	out := CallTranscript{Call: id, State: s.state(id, row.State), Problem: row.Problem, Updated: row.UpdatedAt, Parts: []TranscriptPart{}}
	for _, p := range parts {
		if p.State == partSaid || p.State == partMissing {
			out.Parts = append(out.Parts, TranscriptPart{Side: p.Side, From: p.FromMs / 1000, To: (p.ToMs + 999) / 1000, Text: p.Text, Missing: p.State == partMissing})
		}
	}
	return out, nil
}

// TranscriptFor is Transcript, without calls that came to a wait for anybody but the owner: what was said may be a code.
func (s *Service) TranscriptFor(ctx context.Context, owner bool, id string) (CallTranscript, error) {
	if !owner {
		if r, err := s.st.Q.CallLogGet(ctx, id); err == nil && r.Wait != "" {
			return CallTranscript{}, ErrNotFound
		}
	}
	return s.Transcript(ctx, id)
}

// MayRead says whether somebody other than the owner may read calls: the rule of the call list of agents.
func (s *Service) MayRead(ctx context.Context, owner bool) error {
	if owner || s.agentsMay(ctx) {
		return nil
	}
	return ErrDenied
}

func (s *Service) briefs(ctx context.Context, rows []db.TelCall, needle string) map[string]*TranscriptBrief {
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.Media != "" {
			ids = append(ids, r.ID)
		}
	}
	out := map[string]*TranscriptBrief{}
	if len(ids) == 0 {
		return out
	}
	l, err := s.st.Q.TranscriptBriefs(ctx, db.TranscriptBriefsParams{Needle: needle, Ids: ids})
	if err != nil {
		return out
	}
	for _, b := range l {
		t := &TranscriptBrief{State: s.state(b.CallID, b.State), Problem: b.Problem, Excerpt: b.Excerpt, More: b.Skipped+int64(utf8.RuneCountInString(b.Excerpt)) < b.Size}
		if b.Skipped > 0 {
			t.Excerpt = "…" + t.Excerpt
			t.More = true
		}
		out[b.CallID] = t
	}
	return out
}

// digitsOf is the part of a phone number in a search; "" when the search is not one.
func digitsOf(needle string) string {
	var b strings.Builder
	for _, r := range needle {
		switch {
		case r >= '0' && r <= '9', r == '+' && b.Len() == 0:
			b.WriteRune(r)
		case !strings.ContainsRune(" -().", r):
			return ""
		}
	}
	if b.Len() < 2 {
		return ""
	}
	return b.String()
}

func peersNamed(names map[string]string, needle string) string {
	if needle == "" {
		return ""
	}
	var b strings.Builder
	for peer, name := range names {
		if strings.Contains(fold(name), needle) {
			b.WriteString("\n" + peer)
		}
	}
	return b.String() + "\n"
}
