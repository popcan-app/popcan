package setup

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/numbers/homebox"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox"
)

// strong is a password a box takes for a user: letters of both kinds and digits.
func strong() string {
	for {
		p := random(24)
		if strings.ContainsAny(p, "0123456789") && strings.ToLower(p) != p && strings.ToUpper(p) != p {
			return p
		}
	}
}

// ownName is what Popcan's own user is called on every box, now and later.
func (s *Service) ownName(ctx context.Context) (string, error) {
	name, err := s.q().TelBoxUserGet(ctx)
	if !errors.Is(err, sql.ErrNoRows) {
		return name, err
	}
	seed := s.o.Identity(ctx)
	if seed == "" {
		seed = random(32)
	}
	if err := s.q().TelBoxUserKeep(ctx, fritzbox.UserName(seed)); err != nil {
		return "", err
	}
	return s.q().TelBoxUserGet(ctx)
}

// administrator signs somebody in whose password is not kept. Whoever takes the box ends it with Done.
func (s *Service) administrator(ctx context.Context, cred telephony.Credentials) (*fritzbox.Box, telephony.Credentials, found, error) {
	if cred.Account == "" {
		names, err := s.box.Once(cred).Names(ctx)
		if err != nil {
			return nil, cred, found{}, err
		}
		names = slices.DeleteFunc(names, fritzbox.IsUserName)
		if len(names) == 1 {
			cred.Account, _ = cleanUser(names[0])
		}
		if cred.Account == "" {
			return nil, cred, found{}, faulted(string(fritzbox.FaultUserName))
		}
	}
	b := s.box.Once(cred)
	f, _, err := look(ctx, b)
	if err == nil {
		var rights fritzbox.Rights
		if rights, err = b.Rights(ctx); err == nil && rights["BoxAdmin"] < 2 {
			err = faulted(string(fritzbox.FaultRights))
		}
	}
	if err != nil {
		s.box.Done(ctx, b)
		return nil, cred, f, err
	}
	return b, cred, f, nil
}

// begin starts the job that makes the user, its codes and the first telephone. It ends the session of admin.
func (s *Service) begin(c connected, cred telephony.Credentials, admin *fritzbox.Box) {
	id := c.acc.ID
	ctx, cancel := context.WithCancel(s.ctx)
	j := &job{step: homebox.StepUser, cancel: cancel, done: make(chan struct{})}
	s.with(id, func(st *state) { st.job, st.user, st.phone, st.noCode = j, trouble{}, trouble{}, "" })
	s.jobs.Go(func() {
		defer close(j.done)
		defer cancel()
		defer s.box.Done(ctx, admin)
		step, err := s.own(ctx, c, cred, admin)
		t := troubleOf(step, err)
		if err != nil {
			s.o.Log.Warn("the setup of a box stopped", "account", id, "step", step, "fault", t.fault)
		}
		s.with(id, func(st *state) {
			st.job = nil
			switch step {
			case homebox.StepUser:
				st.user = t
			case homebox.StepPhone:
				st.phone = t
			}
		})
	})
}

func (s *Service) own(ctx context.Context, c connected, cred telephony.Credentials, admin *fritzbox.Box) (homebox.Step, error) {
	name, err := s.ownName(ctx)
	if err != nil {
		return homebox.StepUser, err
	}
	if c, err = s.lost(ctx, c, admin, name); err != nil {
		return homebox.StepUser, err
	}
	password := strong()
	uid, err := admin.SetUser(making(ctx, c.acc.ID, byPress), name, password)
	if err != nil {
		return homebox.StepUser, err
	}
	stays := context.WithoutCancel(ctx)
	if c, err = s.took(stays, c, uid, name, password); err != nil {
		return homebox.StepUser, faulted(homebox.FaultOwner)
	}
	cred.Account, cred.Secret = name, password
	s.box.Box(cred).Retry()
	s.read(stays, c)
	if s.known(c.acc.ID).read.fault != "" {
		return "", nil
	}
	if c.box.CodeSecret == "" {
		if goOn, err := s.codes(ctx, c, cred, admin); !goOn {
			return homebox.StepUser, err
		}
	}
	return homebox.StepPhone, s.firstPhone(ctx, c, cred, admin)
}

// lost forgets the codes of a user that somebody deleted on the box, because a new one may get the same id.
func (s *Service) lost(ctx context.Context, c connected, admin *fritzbox.Box, name string) (connected, error) {
	if c.box.OwnUid == "" || c.box.CodeSecret == "" {
		return c, nil
	}
	if there, err := admin.HasUser(ctx, name); err != nil || there {
		return c, err
	}
	if _, err := s.q().TelBoxSetWay(ctx, db.TelBoxSetWayParams{Way: string(fritzbox.WayPhone), AccountID: c.acc.ID}); err != nil {
		return c, err
	}
	s.forget(ctx, c.box.CodeSecret)
	c.box.Way, c.box.CodeSecret = string(fritzbox.WayPhone), ""
	return c, nil
}

// took stores the user as soon as the box has it. Codes of the same user go on working.
func (s *Service) took(ctx context.Context, c connected, uid, name, password string) (connected, error) {
	way, code := c.box.Way, c.box.CodeSecret
	if c.box.OwnUid != uid || !s.known(c.acc.ID).staleAt.IsZero() {
		way, code = string(fritzbox.WayPhone), ""
	}
	secret, err := s.o.Secrets.Put(ctx, "", passwordSecret(c.acc.Name, name, password))
	if err != nil {
		return c, err
	}
	if err := s.o.Store.Tx(ctx, func(q *db.Queries) error {
		return errors.Join(
			q.TelAccountUpdate(ctx, db.TelAccountUpdateParams{Name: c.acc.Name, Account: name, SecretID: secret, ID: c.acc.ID}),
			second(q.TelBoxSetOwn(ctx, db.TelBoxSetOwnParams{OwnUid: uid, Way: way, CodeSecret: code, AccountID: c.acc.ID})),
		)
	}); err != nil {
		_ = s.o.Secrets.Delete(ctx, secret)
		return c, err
	}
	s.forget(ctx, c.acc.SecretID)
	if code == "" {
		s.forget(ctx, c.box.CodeSecret)
	}
	s.o.Log.Info("popcan has a user of its own on the box", "account", c.acc.ID)
	return s.find(ctx, c.acc.ID)
}

func (s *Service) forget(ctx context.Context, secret string) {
	if secret != "" {
		_ = s.o.Secrets.Delete(ctx, secret)
	}
}

// codes says whether the setup goes on: a box that has none goes on without, one that nobody pressed on does not.
func (s *Service) codes(ctx context.Context, c connected, cred telephony.Credentials, admin *fritzbox.Box) (bool, error) {
	id := c.acc.ID
	secret, used, err := admin.MakeCodes(making(ctx, id, byPress), c.box.OwnUid)
	if f, _ := fritzbox.FaultOf(err); err != nil && f == fritzbox.FaultRefused {
		secret, used, err = s.box.Box(cred).MakeCodes(making(ctx, id, byPress), c.box.OwnUid)
	}
	if err != nil {
		f, _ := fritzbox.FaultOf(err)
		if slices.Contains([]fritzbox.Fault{fritzbox.FaultClock, fritzbox.FaultCodes, fritzbox.FaultRefused, fritzbox.FaultOld}, f) {
			why := string(fritzbox.FaultCodes)
			if f == fritzbox.FaultClock {
				why = string(f)
			}
			s.with(id, func(st *state) { st.noCode = why })
			s.o.Log.Warn("the box has no codes for popcan", "account", id, "fault", f)
			return true, nil
		}
		return false, err
	}
	ctx = context.WithoutCancel(ctx)
	entry, err := s.o.Secrets.Put(ctx, "", codeSecret(c, secret))
	if err != nil {
		return false, faulted(homebox.FaultOwner)
	}
	if _, err := s.q().TelBoxSetOwn(ctx, db.TelBoxSetOwnParams{OwnUid: c.box.OwnUid, Way: string(fritzbox.WayCode), CodeSecret: entry, AccountID: id}); err != nil {
		s.forget(ctx, entry)
		return false, faulted(homebox.FaultOwner)
	}
	s.with(id, func(st *state) { st.codeAt, st.staleAt = used, time.Time{} })
	return true, nil
}

func codeSecret(c connected, value string) secrets.Secret {
	return secrets.Secret{Kind: secrets.KindKey, Name: "Numbers · " + c.acc.Name + " codes", Username: c.acc.Account, Value: value, Note: "Used by Popcan to confirm SMS and telephones on the FRITZ!Box"}
}

// stale says that the box refused a code lately, so no other is tried by itself.
func (s *Service) stale(id string) bool {
	at := s.known(id).staleAt
	return !at.IsZero() && s.o.Now().Sub(at) < fritzbox.LockedFor
}

// firstPhone makes the telephone of a box that has none of Popcan yet, for its SIM card or its only number.
func (s *Service) firstPhone(ctx context.Context, c connected, cred telephony.Credentials, admin *fritzbox.Box) error {
	id := c.acc.ID
	n, row, line, password, err := s.firstRow(ctx, id)
	if err != nil || row.Username == "" || ctx.Err() != nil {
		return err
	}
	s.with(id, func(st *state) {
		if st.job != nil {
			st.job.step, st.job.number, st.job.until = homebox.StepPhone, n.Raw, time.Time{}
		}
	})
	if err := s.make(ctx, c, cred, admin, n, row, line, password); err != nil {
		return err
	}
	s.made(id, row.Username)
	return nil
}

func (s *Service) firstRow(ctx context.Context, id string) (n fritzbox.Number, row db.TelBoxPhone, line, password string, err error) {
	s.storing.Lock()
	defer s.storing.Unlock()
	c, err := s.find(ctx, id)
	if err != nil {
		return n, row, "", "", err
	}
	phones, err := s.q().TelBoxPhones(ctx, id)
	if err != nil || slices.ContainsFunc(phones, func(p db.TelBoxPhone) bool { return p.TrunkID.Valid }) {
		return n, row, "", "", err
	}
	nums := c.numbers()
	i := slices.IndexFunc(nums, func(n fritzbox.Number) bool {
		if len(phones) > 0 {
			return n.Raw == phones[0].Number
		}
		return n.SIM() || len(nums) == 1
	})
	if i < 0 {
		return n, row, "", "", nil
	}
	if line, err = s.lineFor(ctx, c, nums[i], ""); err != nil {
		if f, _ := fritzbox.FaultOf(err); f == homebox.FaultNumber {
			err = nil
		}
		return n, row, "", "", err
	}
	row, password, err = s.prepare(ctx, c, nums[i], line)
	return nums[i], row, line, password, err
}

func (s *Service) made(id, username string) {
	s.with(id, func(st *state) { st.gone[username], st.made = false, s.o.Now() })
}

// unstored is the user a server made that stopped before it kept the password.
func (s *Service) unstored(ctx context.Context, c connected) string {
	name, err := s.q().TelBoxUserGet(ctx)
	if err != nil {
		return ""
	}
	at := telephony.Credentials{Host: c.box.Address, Key: c.box.Certificate, Plain: c.box.Plain == 1}
	if names, err := s.box.Once(at).Names(ctx); err != nil || !slices.Contains(names, name) {
		return ""
	}
	return name
}

// leaveOwn takes Popcan's own user from the box and answers its name when it stays there.
func (s *Service) leaveOwn(ctx context.Context, c connected) string {
	if c.box.OwnUid == "" {
		return s.unstored(ctx, c)
	}
	cred, err := s.cred(ctx, c)
	if err == nil {
		err = s.box.Box(cred).DropUser(ctx, c.acc.Account)
	}
	if err != nil {
		if names, e := s.box.Box(cred).Names(ctx); e == nil && len(names) > 0 && !slices.Contains(names, c.acc.Account) {
			return ""
		}
		s.o.Log.Warn("popcan's own user stays on the box", "account", c.acc.ID)
		return c.acc.Account
	}
	return ""
}
