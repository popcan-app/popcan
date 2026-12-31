package calls

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/voice"
)

const (
	codeRings = 8 * time.Second
	codeTalks = 3 * time.Second
)

var boxCode = regexp.MustCompile(`^\*1[0-9]{3,6}$`)

// DialCode calls a code of the owner's own box and hangs up. No entry in the history, no recording, no notice. An error
// means that the call never reached the box; what the box thinks of the code is not known here.
func (s *Service) DialCode(ctx context.Context, trunk, code string) error {
	if !boxCode.MatchString(code) {
		return ErrInvalid
	}
	if s.phone == nil || s.atBox(ctx, trunk) == nil {
		return ErrNoVoice
	}
	dctx, cancel := context.WithTimeout(ctx, codeRings)
	defer cancel()
	leg, err := s.phone.Dial(dctx, voice.DialRequest{Account: trunk, To: code})
	switch {
	case err == nil:
		go func() {
			defer func() { _ = leg.Hangup(context.WithoutCancel(ctx)) }()
			select {
			case <-leg.Done():
			case <-time.After(codeTalks):
			}
		}()
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	}
	for _, never := range []error{voice.ErrUnreachable, voice.ErrUnknown, voice.ErrInvalid, voice.ErrTooMany, voice.ErrClosed, voice.ErrCertificate} {
		if errors.Is(err, never) {
			return ErrDial
		}
	}
	return nil
}

// boxLine is the line of a box behind a telephone Popcan made there.
type boxLine struct{ bare bool }

// atBox gives the line of a SIP account that is a telephone Popcan made on a box in the owner's home, or nil.
func (s *Service) atBox(ctx context.Context, trunk string) *boxLine {
	r, err := s.st.Q.TelBoxOfTrunk(ctx, trunk)
	if err != nil {
		return nil
	}
	var nums []struct {
		Raw  string
		Bare bool
	}
	_ = json.Unmarshal([]byte(r.Numbers), &nums)
	l := &boxLine{}
	for _, n := range nums {
		if n.Raw == r.Number {
			l.bare = n.Bare
		}
	}
	return l
}

// dial writes a number as a box takes it from its telephones: with 00 for the country and as the telephone itself. A box
// that knows no country puts a plus before whatever goes out over its SIM card, so there the digits go alone.
func (l boxLine) dial(r voice.DialRequest) voice.DialRequest {
	if n, ok := strings.CutPrefix(r.To, "+"); ok {
		if r.To = "00" + n; l.bare {
			r.To = n
		}
	}
	r.From = ""
	return r
}

// boxPeer reads a caller as a box shows it, often without the country of the line.
func boxPeer(p voice.Party, line db.TelLine) voice.Party {
	n := telephony.DialKeys(p.Number)
	if digits := strings.TrimPrefix(n, "+"); isDigits(digits) && len(digits) > 6 && !extension(line.Number) {
		p.Number = fullNumber(n, telephony.CountryOf(line.Number[1:], true))
	}
	return p
}
