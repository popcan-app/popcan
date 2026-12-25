package calls

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"maps"
	"regexp"
	"time"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	callBackKeep = 5 * time.Minute
	maxCallBacks = 64
	// callBackDigits is more than any number that can be typed, so the two are never mixed up.
	callBackDigits = 32
)

// callName is a name of an extension. It starts with a letter and has no escapes, so a caller cannot choose a name that
// the server reads as an outside number.
var callName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,63}$`)

type callBack struct {
	line, name string
	until      time.Time
}

// CallBack is what a device dials to reach a caller by name.
type CallBack struct {
	Line string `json:"line"`
	To   string `json:"to"`
}

// CallBack lets a device dial a name: what devices dial is digits, so it gets some that stand for the name on this line.
func (s *Service) CallBack(ctx context.Context, id string) (CallBack, error) {
	c, err := s.st.Q.CallLogGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return CallBack{}, ErrNotFound
	}
	if err != nil {
		return CallBack{}, err
	}
	line, _, err := s.lineTrunk(ctx, c.LineID)
	if err != nil {
		return CallBack{}, err
	}
	if !extension(line.Number) || !callName.MatchString(c.Peer) || c.Peer == "anonymous" {
		return CallBack{}, ErrInvalid
	}
	digits := make([]byte, callBackDigits)
	_, _ = rand.Read(digits)
	for i := range digits {
		digits[i] = '0' + digits[i]%10
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.backs, func(_ string, b callBack) bool { return !now.Before(b.until) })
	if len(s.backs) >= maxCallBacks {
		return CallBack{}, ErrFull
	}
	s.backs[string(digits)] = callBack{line: line.ID, name: c.Peer, until: now.Add(callBackKeep)}
	return CallBack{Line: line.ID, To: string(digits)}, nil
}

func (s *Service) toDial(typed string, line db.TelLine) checkedNumber {
	s.mu.Lock()
	b, ok := s.backs[typed]
	s.mu.Unlock()
	if ok && b.line == line.ID && s.now().Before(b.until) {
		return checkedNumber{to: b.name}
	}
	return checkNumber(typed, line.Number)
}

// NumberCheck says whether a typed number can be called and what has to be asked first.
type NumberCheck struct {
	Problem string `json:"problem,omitempty" enum:"emergency,invalid" doc:"Why it cannot be called from this line"`
	Cost    string `json:"cost,omitempty" enum:"premium,shared,satellite,short" doc:"Why the call may cost extra; Popcan asks before it dials"`
}

// CheckNumber looks at a number the way a call to it will be looked at. Of a line that only sends SMS it says no more
// than that nobody writes to an emergency number.
func (s *Service) CheckNumber(ctx context.Context, line, typed string) (NumberCheck, error) {
	l, _, err := s.lineTrunk(ctx, line)
	if errors.Is(err, ErrNoVoice) {
		if checkNumber(typed, l.Number).code == wire.CodeEmergency {
			return NumberCheck{Problem: string(wire.CodeEmergency)}, nil
		}
		return NumberCheck{}, nil
	}
	if err != nil {
		return NumberCheck{}, err
	}
	n := checkNumber(typed, l.Number)
	if n.code == wire.CodeConfirm {
		return NumberCheck{Cost: string(n.reason)}, nil
	}
	return NumberCheck{Problem: string(n.code)}, nil
}
