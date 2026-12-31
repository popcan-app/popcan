package setup

import (
	"context"
	"crypto/rand"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/calls"
	"github.com/popcan-app/popcan/internal/numbers/homebox"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox"
	"github.com/popcan-app/popcan/internal/voice"
)

const (
	dropLimit  = time.Minute
	lookEvery  = time.Minute
	lookAgain  = 10 * time.Minute
	firstSigns = 2 * time.Minute
	letters    = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	registered = string(voice.RegRegistered)
)

type job struct {
	step   homebox.Step
	number string
	cancel context.CancelFunc
	done   chan struct{}
	until  time.Time
}

func random(n int) string {
	b := make([]byte, 0, n)
	one := make([]byte, 1)
	for len(b) < n {
		_, _ = rand.Read(one)
		if int(one[0]) < 4*len(letters) {
			b = append(b, letters[int(one[0])%len(letters)])
		}
	}
	return string(b)
}

func typed(s string) string {
	n := telephony.DialKeys(s)
	if r, ok := strings.CutPrefix(n, "00"); ok {
		n = "+" + r
	}
	if !strings.HasPrefix(n, "+") || strings.HasPrefix(n, "+0") {
		return ""
	}
	if n = telephony.Normalize(n); !strings.HasPrefix(n, "+") {
		return ""
	}
	return n
}

func (s *Service) MakePhone(ctx context.Context, id string, in homebox.NumbersBoxPhoneInput) (homebox.NumbersBox, error) {
	var none homebox.NumbersBox
	s.storing.Lock()
	defer s.storing.Unlock()
	c, err := s.find(ctx, id)
	if err != nil {
		return none, err
	}
	if s.known(id).job != nil {
		return none, homebox.ErrBusy
	}
	nums := c.numbers()
	i := slices.IndexFunc(nums, func(n fritzbox.Number) bool { return n.Raw == in.Number || n.Full != "" && n.Full == in.Number })
	if i < 0 {
		return none, homebox.ErrInvalid
	}
	n := nums[i]
	line, err := s.lineFor(ctx, c, n, in.Full)
	if err != nil {
		return none, err
	}
	if c.acc.SecretID == "" {
		return none, faulted(homebox.FaultOwner)
	}
	cred, err := s.cred(ctx, c)
	if err != nil {
		return none, faulted(homebox.FaultSecret)
	}
	row, password, err := s.prepare(ctx, c, n, line)
	if err != nil {
		return none, err
	}
	jctx, cancel := context.WithCancel(s.ctx)
	j := &job{step: homebox.StepPhone, number: n.Raw, cancel: cancel, done: make(chan struct{})}
	s.with(id, func(st *state) { st.job, st.phone = j, trouble{} })
	s.jobs.Go(func() {
		defer close(j.done)
		defer cancel()
		err := s.make(jctx, c, cred, nil, n, row, line, password)
		if err != nil {
			s.o.Log.Warn("no telephone made on the box", "account", id, "fault", troubleOf(homebox.StepPhone, err).fault)
		}
		if err == nil {
			s.made(id, row.Username)
		}
		s.with(id, func(st *state) { st.job, st.phone = nil, troubleOf(homebox.StepPhone, err) })
	})
	return s.Get(ctx, id)
}

// lineFor is the line of a number, made when the owner says its country.
func (s *Service) lineFor(ctx context.Context, c connected, n fritzbox.Number, full string) (string, error) {
	find := func() (byRaw, byNumber db.TelLine, err error) {
		lines, err := s.q().TelLineList(ctx)
		for _, l := range lines {
			if l.AccountID != c.acc.ID {
				continue
			}
			if l.RemoteID == n.Raw {
				byRaw = l
			}
			if l.Number == full {
				byNumber = l
			}
		}
		return byRaw, byNumber, err
	}
	if full = typed(full); n.Full != "" {
		full = n.Full
	}
	have, other, err := find()
	if err != nil || have.ID != "" {
		return have.ID, err
	}
	if full == "" {
		return "", faulted(homebox.FaultNumber)
	}
	if other.ID != "" {
		return "", homebox.ErrInvalid
	}
	if err := s.numbers.AddNumbers(ctx, c.acc.ID, []telephony.Number{{Number: full, RemoteID: n.Raw, Caps: fritzbox.Caps(n, c.box.Sms == 1)}}); err != nil {
		return "", err
	}
	if have, _, err = find(); err == nil && have.ID == "" {
		err = homebox.ErrInvalid
	}
	return have.ID, err
}

// prepare stores the user and the password of a telephone before the box hears of it.
func (s *Service) prepare(ctx context.Context, c connected, n fritzbox.Number, line string) (db.TelBoxPhone, string, error) {
	var none db.TelBoxPhone
	phones, err := s.q().TelBoxPhones(ctx, c.acc.ID)
	if err != nil {
		return none, "", err
	}
	i := slices.IndexFunc(phones, func(p db.TelBoxPhone) bool { return p.Number == n.Raw })
	if i >= 0 && phones[i].SecretID != "" {
		if password, err := s.o.Secrets.Value(ctx, phones[i].SecretID, reader); err == nil {
			return phones[i], password, nil
		}
	}
	if i < 0 || !phones[i].TrunkID.Valid {
		trunks, err := s.q().CallTrunkList(ctx)
		if err != nil {
			return none, "", err
		}
		if len(trunks) >= voice.MaxTrunks || i < 0 && len(phones) >= fritzbox.MaxPhones {
			return none, "", homebox.ErrFull
		}
		for _, t := range trunks {
			if t.LineID.String == line && (i < 0 || t.Username != phones[i].Username) {
				return none, "", homebox.ErrExists
			}
		}
	}
	row, password := db.TelBoxPhone{AccountID: c.acc.ID, Number: n.Raw, Username: "popcan-" + random(8)}, random(24)
	if i >= 0 {
		row = phones[i]
	}
	row.SecretID, err = s.o.Secrets.Put(ctx, "", secrets.Secret{Kind: secrets.KindPassword, Name: "Numbers · " + c.acc.Name + " telephone", Username: row.Username, Value: password, Note: "Used by Popcan while it makes a telephone on the FRITZ!Box"})
	if err != nil {
		return none, "", err
	}
	if i >= 0 {
		_, err = s.q().TelBoxPhoneSetSecret(ctx, db.TelBoxPhoneSetSecretParams{SecretID: row.SecretID, AccountID: row.AccountID, Number: row.Number})
	} else {
		err = s.q().TelBoxPhoneInsert(ctx, db.TelBoxPhoneInsertParams{AccountID: row.AccountID, Number: row.Number, Username: row.Username, SecretID: row.SecretID, CreatedAt: s.o.Now().Unix()})
	}
	if err != nil {
		_ = s.o.Secrets.Delete(context.WithoutCancel(ctx), row.SecretID)
	}
	return row, password, err
}

// make asks for a confirmation only when the one that admin was given does not do; admin may be missing.
func (s *Service) make(ctx context.Context, c connected, cred telephony.Credentials, admin *fritzbox.Box, n fritzbox.Number, row db.TelBoxPhone, line, password string) error {
	b, name := s.box.Box(cred), "Popcan"
	if have, err := b.Phones(ctx); err == nil {
		for i := 2; slices.ContainsFunc(have, func(p fritzbox.Phone) bool { return p.Name == name && p.User != row.Username }); i++ {
			name = "Popcan " + strconv.Itoa(i)
		}
	}
	phone, err := fritzbox.NewPhone{User: row.Username, Password: password, Name: name, Number: n}, error(nil)
	if admin != nil {
		_, err = admin.SetPhone(making(ctx, c.acc.ID, byNobody), phone)
	}
	if f, _ := fritzbox.FaultOf(err); admin == nil || err != nil && f == fritzbox.FaultConfirmNobody {
		_, err = b.SetPhone(making(ctx, c.acc.ID, byAny), phone)
	}
	if err != nil {
		return err
	}
	if err := s.finish(context.WithoutCancel(ctx), c, row, line, password); err != nil {
		return err
	}
	s.abroad(ctx, c, b, admin, row.Username)
	return nil
}

// abroad lets the telephone call numbers with a country. Without that the telephone still takes calls.
func (s *Service) abroad(ctx context.Context, c connected, b, admin *fritzbox.Box, user string) {
	err := error(nil)
	if admin != nil {
		err = admin.AllowAbroad(making(ctx, c.acc.ID, byPress), user)
	}
	f, _ := fritzbox.FaultOf(err)
	unanswered := slices.Contains([]fritzbox.Fault{fritzbox.FaultConfirmExpired, fritzbox.FaultConfirmBusy, fritzbox.FaultConfirmHeld}, f)
	if admin == nil || err != nil && !unanswered && ctx.Err() == nil {
		err = b.AllowAbroad(making(ctx, c.acc.ID, byAny), user)
	}
	if err != nil {
		s.o.Log.Warn("the box lets Popcan call only its own country", "account", c.acc.ID, "fault", troubleOf(homebox.StepPhone, err).fault)
	}
}

// finish signs a telephone that is on the box in.
func (s *Service) finish(ctx context.Context, c connected, row db.TelBoxPhone, line, password string) error {
	id := row.TrunkID.String
	if id == "" {
		trunks, err := s.q().CallTrunkList(ctx)
		if err != nil {
			return err
		}
		for _, t := range trunks {
			if t.LineID.String == line && t.Username == row.Username {
				id = t.AccountID
			}
		}
	}
	var t calls.SipTrunk
	var err error
	if id == "" {
		t, err = s.calls.CreateTrunk(ctx, trunk(c, row, line, password))
	} else {
		t, err = s.calls.UpdateTrunk(ctx, id, trunk(c, row, "", password))
	}
	if err != nil {
		return faulted(homebox.FaultSIP)
	}
	params := db.TelBoxPhoneReadyParams{AccountID: row.AccountID, Number: row.Number}
	params.TrunkID.String, params.TrunkID.Valid = t.ID, true
	if _, err := s.q().TelBoxPhoneReady(ctx, params); err != nil {
		return err
	}
	if row.SecretID != "" {
		_ = s.o.Secrets.Delete(ctx, row.SecretID)
	}
	s.o.Log.Info("telephone made on the box", "account", c.acc.ID, "sip", t.ID)
	return nil
}

func (s *Service) StopPhone(ctx context.Context, id string) (homebox.NumbersBox, error) {
	if _, err := s.find(ctx, id); err != nil {
		return homebox.NumbersBox{}, err
	}
	s.endJob(ctx, id)
	return s.Get(ctx, id)
}

func (s *Service) endJob(ctx context.Context, id string) {
	if j := s.known(id).job; j != nil {
		j.cancel()
		select {
		case <-j.done:
		case <-ctx.Done():
		}
	}
}

// checkPhones finds telephones that somebody removed on the box, and those a stopped server left without a SIP account.
func (s *Service) checkPhones(ctx context.Context, c connected, cred telephony.Credentials) {
	rows, err := s.q().TelBoxPhones(ctx, c.acc.ID)
	if err != nil || len(rows) == 0 || s.known(c.acc.ID).job != nil {
		return
	}
	have, err := s.box.Box(cred).Phones(ctx)
	s.with(c.acc.ID, func(st *state) { st.checked = s.o.Now() })
	if err != nil {
		return
	}
	lines, err := s.q().TelLineList(ctx)
	if err != nil {
		return
	}
	for _, r := range rows {
		there := slices.ContainsFunc(have, func(p fritzbox.Phone) bool { return p.User == r.Username })
		s.with(c.acc.ID, func(st *state) { st.gone[r.Username] = !there && r.TrunkID.Valid })
		if !there || r.SecretID == "" || r.TrunkID.Valid {
			continue
		}
		password, err := s.o.Secrets.Value(ctx, r.SecretID, reader)
		i := slices.IndexFunc(lines, func(l db.TelLine) bool { return l.AccountID == r.AccountID && l.RemoteID == r.Number })
		if err != nil || i < 0 {
			continue
		}
		if err := s.finish(ctx, c, r, lines[i].ID, password); err != nil {
			s.o.Log.Warn("a telephone on the box is not signed in", "account", c.acc.ID)
		}
	}
}

// Run takes up what a stopped server left and looks after telephones whose sign-in the box refuses. It ends the jobs.
func (s *Service) Run(ctx context.Context) {
	defer s.jobs.Wait()
	defer s.stop()
	t := time.NewTicker(lookEvery)
	defer t.Stop()
	s.followAll(ctx)
	for {
		s.look(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) followAll(ctx context.Context) {
	boxes, err := s.q().TelBoxes(ctx)
	if err != nil {
		return
	}
	for _, b := range boxes {
		if c, err := s.find(ctx, b.AccountID); err == nil {
			s.follow(ctx, c, false)
		}
	}
}

func (s *Service) look(ctx context.Context) {
	boxes, err := s.q().TelBoxes(ctx)
	if err != nil {
		return
	}
	for _, b := range boxes {
		if ctx.Err() != nil {
			return
		}
		if last := s.known(b.AccountID).checked; !last.IsZero() && s.o.Now().Sub(last) < lookAgain {
			continue
		}
		phones, err := s.q().TelBoxPhones(ctx, b.AccountID)
		if err != nil || !slices.ContainsFunc(phones, func(p db.TelBoxPhone) bool { return s.odd(ctx, p) }) {
			continue
		}
		c, err := s.find(ctx, b.AccountID)
		if err != nil {
			continue
		}
		if cred, err := s.cred(ctx, c); err == nil {
			s.checkPhones(ctx, c, cred)
		}
	}
}

func (s *Service) odd(ctx context.Context, p db.TelBoxPhone) bool {
	if !p.TrunkID.Valid {
		return p.SecretID != ""
	}
	t, err := s.calls.SipTrunk(ctx, p.TrunkID.String)
	return err == nil && t.State == string(voice.RegFailed) && (t.Error == string(voice.RegAuth) || t.Error == string(voice.RegUnknownUser))
}

// Drop removes the telephones and the user of Popcan before a box is disconnected and says how many telephones stay.
// Codes or the telephone itself confirm that, as nobody is asked for a press here.
func (s *Service) Drop(ctx context.Context, id string) int {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dropLimit)
	defer cancel()
	s.endJob(ctx, id)
	c, err := s.find(ctx, id)
	if err != nil {
		return 0
	}
	rows, err := s.q().TelBoxPhones(ctx, id)
	if err != nil {
		return 0
	}
	left := 0
	cred, credErr := s.cred(ctx, c)
	for _, r := range rows {
		err := credErr
		if err == nil && left == 0 {
			err = s.box.Box(cred).DropPhone(ctx, r.Username)
		}
		if err != nil || left > 0 {
			left++
			continue
		}
		if r.TrunkID.Valid {
			err = s.calls.DeleteTrunk(ctx, r.TrunkID.String)
		} else {
			_, err = s.q().TelBoxPhoneDelete(ctx, db.TelBoxPhoneDeleteParams{AccountID: id, Number: r.Number})
		}
		if err != nil {
			s.o.Log.Warn("the SIP account of a removed telephone stays", "account", id)
		}
	}
	user := s.leaveOwn(ctx, c)
	after := context.WithoutCancel(ctx)
	for _, r := range rows {
		if r.SecretID != "" {
			_ = s.o.Secrets.Delete(after, r.SecretID)
		}
	}
	if c.box.CodeSecret != "" {
		_ = s.o.Secrets.Delete(after, c.box.CodeSecret)
	}
	if credErr == nil {
		s.box.Box(cred).SignOut(ctx)
	}
	s.mu.Lock()
	delete(s.state, id)
	s.mu.Unlock()
	if left > 0 || user != "" {
		s.o.Left(after, c.acc.Name, left, user)
	}
	return left
}
