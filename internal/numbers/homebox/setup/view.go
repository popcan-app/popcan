package setup

import (
	"context"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/numbers/homebox"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox"
	"github.com/popcan-app/popcan/internal/voice"
)

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func (s *Service) Get(ctx context.Context, id string) (homebox.NumbersBox, error) {
	c, err := s.find(ctx, id)
	if err != nil {
		return homebox.NumbersBox{}, err
	}
	phones, err := s.q().TelBoxPhones(ctx, id)
	if err != nil {
		return homebox.NumbersBox{}, err
	}
	lines, err := s.q().TelLineList(ctx)
	if err != nil {
		return homebox.NumbersBox{}, err
	}
	s.mu.Lock()
	st := state{}
	if known := s.state[id]; known != nil {
		st = *known
	}
	var until time.Time
	making, step := "", homebox.Step("")
	if st.job != nil {
		until, making, step = st.job.until, st.job.number, st.job.step
	}
	gone := map[string]bool{}
	for _, p := range phones {
		if st.gone[p.Username] {
			gone[p.Username] = true
		}
	}
	s.mu.Unlock()

	out := homebox.NumbersBox{
		ID: id, Name: c.acc.Name, Address: c.box.Address, User: c.acc.Account, Own: c.box.OwnUid != "" || c.acc.SecretID == "", Certificate: c.box.Certificate, Offered: c.box.Offered, Plain: c.box.Plain == 1,
		Numbers: []homebox.NumbersBoxNumber{},
		Confirm: homebox.NumbersBoxConfirm{
			On: c.box.Confirms == 1, Way: c.box.Way, HasCode: c.box.CodeSecret != "", NoCode: st.noCode, HeldUntil: unix(s.Tries(ctx, c.box.Address).Held(s.o.Now())),
		},
	}
	if st.pressBy.After(s.o.Now()) {
		out.Confirm.PressBy = st.pressBy.Unix()
	}
	byNumber := map[string]db.TelBoxPhone{}
	for _, p := range phones {
		byNumber[p.Number] = p
	}
	nums := c.numbers()
	for _, n := range nums {
		v := homebox.NumbersBoxNumber{Number: n.Raw, Full: n.Full, SIM: n.SIM(), Phone: "none"}
		for _, l := range lines {
			if l.AccountID == id && l.RemoteID == n.Raw {
				v.Line, v.Full = l.ID, l.Number
			}
		}
		if p := byNumber[n.Raw]; p.TrunkID.Valid {
			v.Trunk = p.TrunkID.String
			if !gone[p.Username] {
				v.Phone = "ready"
			}
		}
		if making == n.Raw {
			v.Phone = "making"
		}
		out.Numbers = append(out.Numbers, v)
	}
	out.Steps = append(slices.Insert(readSteps(c, st, len(nums)), 1, userStep(c, st, step, until)), phoneStep(st, step == homebox.StepPhone, until, len(gone), phones), s.callStep(ctx, phones, len(gone) == 0 && s.o.Now().Sub(st.made) < firstSigns))
	return out, nil
}

// readSteps are the steps one sign-in goes through; what comes after the one that failed is open.
func readSteps(c connected, st state, numbers int) []homebox.NumbersBoxStep {
	t := st.read
	switch {
	case c.acc.Error == "" && t.step == homebox.StepSignIn:
		t = trouble{}
	case c.acc.Error != "" && t.fault == "":
		t = trouble{step: homebox.StepSignIn, fault: map[string]string{"auth": string(fritzbox.FaultAuth), "connect": string(fritzbox.FaultAway), "secret": homebox.FaultSecret}[c.acc.Error]}
		if t.fault == "" {
			t.fault = string(fritzbox.FaultBox)
		}
	}
	good := map[homebox.Step]homebox.State{homebox.StepSignIn: homebox.StateDone, homebox.StepNumbers: homebox.StateDone, homebox.StepSMS: homebox.StateDone}
	if numbers == 0 {
		good[homebox.StepNumbers] = homebox.StateNone
	}
	if c.box.Sms == 0 {
		good[homebox.StepSMS] = homebox.StateNone
	}
	var out []homebox.NumbersBoxStep
	failed := false
	for _, step := range []homebox.Step{homebox.StepSignIn, homebox.StepNumbers, homebox.StepSMS} {
		v := homebox.NumbersBoxStep{Step: string(step), State: string(good[step])}
		if failed {
			v.State = string(homebox.StateOpen)
		}
		if t.step == step && t.fault != "" {
			failed = true
			v.State, v.Fault, v.Until = string(homebox.StateFailed), t.fault, unix(t.until)
		}
		out = append(out, v)
	}
	return out
}

func userStep(c connected, st state, step homebox.Step, until time.Time) homebox.NumbersBoxStep {
	v := homebox.NumbersBoxStep{Step: string(homebox.StepUser), State: string(homebox.StateOpen)}
	switch {
	case step == homebox.StepUser && !until.IsZero():
		v.State, v.Until = string(homebox.StateWaiting), until.Unix()
	case step == homebox.StepUser:
		v.State = string(homebox.StateRunning)
	case st.user.fault != "":
		v.State, v.Fault, v.Until = string(homebox.StateFailed), st.user.fault, unix(st.user.until)
	case c.acc.SecretID == "":
		v.State, v.Fault = string(homebox.StateFailed), homebox.FaultOwner
	case c.box.OwnUid != "":
		v.State = string(homebox.StateDone)
	}
	return v
}

func phoneStep(st state, making bool, until time.Time, gone int, phones []db.TelBoxPhone) homebox.NumbersBoxStep {
	v := homebox.NumbersBoxStep{Step: string(homebox.StepPhone), State: string(homebox.StateOpen)}
	ready := false
	for _, p := range phones {
		ready = ready || p.TrunkID.Valid
	}
	switch {
	case making && !until.IsZero():
		v.State, v.Until = string(homebox.StateWaiting), until.Unix()
	case making:
		v.State = string(homebox.StateRunning)
	case st.phone.fault != "":
		v.State, v.Fault, v.Until = string(homebox.StateFailed), st.phone.fault, unix(st.phone.until)
	case gone > 0:
		v.State, v.Fault = string(homebox.StateFailed), homebox.FaultPhoneGone
	case ready:
		v.State = string(homebox.StateDone)
	}
	return v
}

func (s *Service) callStep(ctx context.Context, phones []db.TelBoxPhone, fresh bool) homebox.NumbersBoxStep {
	v := homebox.NumbersBoxStep{Step: string(homebox.StepCalls), State: string(homebox.StateOpen)}
	for _, p := range phones {
		if !p.TrunkID.Valid {
			continue
		}
		t, err := s.calls.SipTrunk(ctx, p.TrunkID.String)
		switch {
		case err != nil || t.State == string(voice.RegFailed) && !fresh:
			v.State, v.Fault = string(homebox.StateFailed), homebox.FaultSIP
			return v
		case t.State != registered:
			v.State = string(homebox.StateRunning)
		case v.State == string(homebox.StateOpen):
			v.State = string(homebox.StateDone)
		}
	}
	return v
}
