package calls

import (
	"context"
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
	if s.phone == nil || !s.atBox(ctx, trunk) {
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

// atBox says whether a SIP account is a telephone Popcan made on a box in the owner's home.
func (s *Service) atBox(ctx context.Context, trunk string) bool {
	n, err := s.st.Q.TelBoxHasTrunk(ctx, trunk)
	return err == nil && n > 0
}

// boxDial writes a number as a box takes it from its telephones: with 00 for the country and as the telephone itself.
func boxDial(r voice.DialRequest) voice.DialRequest {
	if n, ok := strings.CutPrefix(r.To, "+"); ok {
		r.To = "00" + n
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
