package setup

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/numbers/homebox"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox"
	"github.com/popcan-app/popcan/internal/totp"
)

// codeLeft is how long a code has to be good for still when it is sent.
const codeLeft = 5 * time.Second

var errNobody = errors.New("homebox: nobody confirms")

type makingKey struct{}

// making marks the job of a telephone, for which the owner stands at the box.
func making(ctx context.Context) context.Context {
	return context.WithValue(ctx, makingKey{}, true)
}

type confirmer struct {
	s    *Service
	cred telephony.Credentials
}

// Confirmer gives the confirmations of the box with these credentials.
func (s *Service) Confirmer(cred telephony.Credentials) fritzbox.Confirmer { return confirmer{s, cred} }

func (c confirmer) find(ctx context.Context) (connected, error) {
	boxes, err := c.s.q().TelBoxesAt(ctx, c.cred.Host)
	if err != nil {
		return connected{}, err
	}
	for _, b := range boxes {
		if got, err := c.s.find(ctx, b.AccountID); err == nil && got.acc.Account == c.cred.Account {
			return got, nil
		}
	}
	return connected{}, errNobody
}

// phone is a telephone of the box that is signed in right now.
func (c confirmer) phone(ctx context.Context, id string) string {
	rows, err := c.s.q().TelBoxPhones(ctx, id)
	if err != nil {
		return ""
	}
	gone := map[string]bool{}
	c.s.with(id, func(st *state) {
		for u, g := range st.gone {
			gone[u] = g
		}
	})
	for _, r := range rows {
		if !r.TrunkID.Valid || gone[r.Username] {
			continue
		}
		if t, err := c.s.calls.SipTrunk(ctx, r.TrunkID.String); err == nil && t.State == registered {
			return t.ID
		}
	}
	return ""
}

func (c confirmer) Ready(ctx context.Context) (fritzbox.Way, error) {
	got, err := c.find(ctx)
	if err != nil {
		return "", err
	}
	deaf := c.s.known(got.acc.ID).deaf
	if ctx.Value(makingKey{}) != nil {
		if !deaf && c.phone(ctx, got.acc.ID) != "" {
			return fritzbox.WayPhone, nil
		}
		return fritzbox.WayPress, nil
	}
	switch fritzbox.Way(got.box.Way) {
	case fritzbox.WayPhone:
		if (!deaf || got.box.CodeSecret == "") && c.phone(ctx, got.acc.ID) != "" {
			return fritzbox.WayPhone, nil
		}
		if got.box.CodeSecret != "" {
			return c.coded(ctx, got)
		}
	case fritzbox.WayCode:
		return c.coded(ctx, got)
	case fritzbox.WayPress:
		if telephony.PersonWaits(ctx) {
			return fritzbox.WayPress, nil
		}
	}
	return "", errNobody
}

// coded reads the secret before anything is started on the box.
func (c confirmer) coded(ctx context.Context, got connected) (fritzbox.Way, error) {
	if _, err := c.secret(ctx, got); err != nil {
		return "", err
	}
	return fritzbox.WayCode, nil
}

func (c confirmer) secret(ctx context.Context, got connected) ([]byte, error) {
	v, err := c.s.o.Secrets.Value(ctx, got.box.CodeSecret, reader)
	if err != nil {
		return nil, err
	}
	return totp.ParseSecret(v)
}

func (c confirmer) Dial(ctx context.Context, code string) error {
	got, err := c.find(ctx)
	if err != nil {
		return err
	}
	t := c.phone(ctx, got.acc.ID)
	if t == "" {
		return errNobody
	}
	c.s.with(got.acc.ID, func(st *state) { st.dialled = true })
	return c.s.calls.DialCode(ctx, t, code)
}

// Code never gives the same code twice, because the box takes each once.
func (c confirmer) Code(ctx context.Context) (string, error) {
	got, err := c.find(ctx)
	if err != nil {
		return "", err
	}
	secret, err := c.secret(ctx, got)
	if err != nil {
		return "", err
	}
	for range 3 {
		now := c.s.o.Now()
		code, issued := totp.Code(secret, now)
		next := issued.Add(totp.Period * time.Second)
		fresh := false
		c.s.with(got.acc.ID, func(st *state) {
			if fresh = !st.codeAt.Equal(issued) && next.Sub(now) >= codeLeft; fresh {
				st.codeAt = issued
			}
		})
		if fresh {
			return code, nil
		}
		if err := c.s.o.Wait(ctx, next.Sub(now)); err != nil {
			return "", err
		}
	}
	return "", errNobody
}

func (c confirmer) Waiting(ctx context.Context, until time.Time) {
	got, err := c.find(ctx)
	if err != nil {
		return
	}
	c.s.with(got.acc.ID, func(st *state) {
		st.pressBy = until
		if st.job != nil && ctx.Value(makingKey{}) != nil {
			st.job.until = until
		}
	})
}

func encodeTries(t fritzbox.Tries) string {
	l := make([]int64, len(t))
	for i, at := range t {
		l[i] = at.Unix()
	}
	b, _ := json.Marshal(l)
	return string(b)
}

// Tries are the failed confirmations at an address, over a restart and over a disconnected account.
func (s *Service) Tries(ctx context.Context, host string) fritzbox.Tries {
	s.mu.Lock()
	kept, ok := s.tries[host]
	s.mu.Unlock()
	if ok {
		return kept
	}
	boxes, err := s.q().TelBoxesAt(ctx, host)
	if err != nil || len(boxes) == 0 {
		return nil
	}
	var l []int64
	_ = json.Unmarshal([]byte(boxes[0].Failed), &l)
	out := make(fritzbox.Tries, 0, len(l))
	for _, at := range l {
		out = append(out, time.Unix(at, 0))
	}
	return out
}

// SetTries hears of the beginning and of the end of every confirmation.
func (s *Service) SetTries(ctx context.Context, host string, t fritzbox.Tries) {
	ctx = context.WithoutCancel(ctx)
	s.mu.Lock()
	if len(s.tries) >= 64 {
		clear(s.tries)
	}
	worked := len(t) < len(s.tries[host])
	s.tries[host] = t
	s.mu.Unlock()
	if _, err := s.q().TelBoxSetFailed(ctx, db.TelBoxSetFailedParams{Failed: encodeTries(t), Address: host}); err != nil {
		s.o.Log.Warn("a confirmation of a box is not noted")
	}
	boxes, err := s.q().TelBoxesAt(ctx, host)
	if err != nil {
		return
	}
	for _, b := range boxes {
		s.with(b.AccountID, func(st *state) {
			st.pressBy = time.Time{}
			if st.dialled {
				st.dialled, st.deaf = false, !worked
			}
		})
	}
}

func (s *Service) SetConfirm(ctx context.Context, id string, in homebox.NumbersBoxConfirmInput) (homebox.NumbersBox, error) {
	var none homebox.NumbersBox
	s.storing.Lock()
	defer s.storing.Unlock()
	c, err := s.find(ctx, id)
	if err != nil {
		return none, err
	}
	kept := c.box.CodeSecret
	if in.Secret != "" {
		if _, err := totp.ParseSecret(in.Secret); err != nil {
			return none, faulted(homebox.FaultSecret)
		}
		kept, err = s.o.Secrets.Put(ctx, kept, secrets.Secret{Kind: secrets.KindKey, Name: "Numbers · " + c.acc.Name + " codes", Username: c.acc.Account, Value: in.Secret, Note: "Used by Popcan to confirm SMS on the FRITZ!Box"})
		if err != nil {
			return none, err
		}
	}
	switch fritzbox.Way(in.Way) {
	case fritzbox.WayPhone, fritzbox.WayPress:
	case fritzbox.WayCode:
		if kept == "" {
			return none, faulted(homebox.FaultSecret)
		}
	default:
		return none, homebox.ErrInvalid
	}
	if _, err := s.q().TelBoxSetWay(ctx, db.TelBoxSetWayParams{Way: in.Way, CodeSecret: kept, AccountID: id}); err != nil {
		return none, err
	}
	return s.Get(ctx, id)
}
