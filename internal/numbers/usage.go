package numbers

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
)

const (
	callsEvery    = 10 * time.Minute
	callsFirst    = 7 * 24 * time.Hour
	callsOverlap  = time.Hour
	balanceEvery  = 30 * time.Minute
	pendingTTL    = 24 * time.Hour
	microsPerCent = 10_000
)

var signsURL = map[string]bool{"twilio": true, "plivo": true}

type NumbersMoney struct {
	Micros   int64  `json:"micros"`
	Currency string `json:"currency"`
}

type NumbersAccountUsage struct {
	Account    string       `json:"account"`
	HasBalance bool         `json:"hasBalance"`
	Balance    NumbersMoney `json:"balance"`
	HasSpend   bool         `json:"hasSpend"`
	MonthSpend NumbersMoney `json:"monthSpend"`
	CheckedAt  int64        `json:"checkedAt"`
}

type NumbersLineUsage struct {
	Line string         `json:"line"`
	Sent int            `json:"sent"`
	Cost []NumbersMoney `json:"cost"`
}

type NumbersUsage struct {
	Since          int64                 `json:"since"`
	Sent           int                   `json:"sent"`
	Spend          []NumbersMoney        `json:"spend"`
	Accounts       []NumbersAccountUsage `json:"accounts"`
	Lines          []NumbersLineUsage    `json:"lines"`
	StopAtCents    int                   `json:"stopAtCents"`
	StopAtMessages int                   `json:"stopAtMessages"`
	Paused         bool                  `json:"paused"`
}

type NumbersRelease struct {
	Released bool `json:"released"`
}

func (s *Service) monthStart() time.Time {
	n := s.now().UTC()
	return time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func (s *Service) intSetting(ctx context.Context, key string) int {
	n, err := strconv.Atoi(s.setting(ctx, key))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func (s *Service) paused(ctx context.Context) bool {
	cents, msgs := s.intSetting(ctx, KeyStopAtCents), s.intSetting(ctx, KeyStopAtMessages)
	if cents == 0 && msgs == 0 {
		return false
	}
	rows, err := s.st.Q.TelSpendSince(ctx, s.monthStart().Unix())
	if err != nil {
		return true
	}
	sent := int64(0)
	for _, r := range rows {
		sent += r.Sent
		if cents > 0 && r.Cost >= int64(cents)*microsPerCent {
			return true
		}
	}
	return msgs > 0 && sent >= int64(msgs)
}

func (s *Service) Usage(ctx context.Context) (NumbersUsage, error) {
	since := s.monthStart().Unix()
	out := NumbersUsage{
		Since: since, Spend: []NumbersMoney{}, Accounts: []NumbersAccountUsage{}, Lines: []NumbersLineUsage{},
		StopAtCents: s.intSetting(ctx, KeyStopAtCents), StopAtMessages: s.intSetting(ctx, KeyStopAtMessages), Paused: s.paused(ctx),
	}
	rows, err := s.st.Q.TelSpendSince(ctx, since)
	if err != nil {
		return NumbersUsage{}, err
	}
	for _, r := range rows {
		out.Sent += int(r.Sent)
		if r.Cost > 0 {
			out.Spend = append(out.Spend, NumbersMoney{Micros: r.Cost, Currency: r.Currency})
		}
	}
	lines, err := s.st.Q.TelLineSpendSince(ctx, since)
	if err != nil {
		return NumbersUsage{}, err
	}
	for _, r := range lines {
		if n := len(out.Lines); n == 0 || out.Lines[n-1].Line != r.LineID {
			out.Lines = append(out.Lines, NumbersLineUsage{Line: r.LineID, Cost: []NumbersMoney{}})
		}
		l := &out.Lines[len(out.Lines)-1]
		l.Sent += int(r.Sent)
		if r.Cost > 0 {
			l.Cost = append(l.Cost, NumbersMoney{Micros: r.Cost, Currency: r.Currency})
		}
	}
	accs, err := s.st.Q.TelAccountList(ctx)
	if err != nil {
		return NumbersUsage{}, err
	}
	for _, a := range accs {
		u := NumbersAccountUsage{Account: a.ID, CheckedAt: a.BalanceAt, HasBalance: a.BalanceAt > 0, HasSpend: a.BalanceAt > 0 && a.MonthSpend >= 0}
		if u.HasBalance {
			u.Balance = NumbersMoney{Micros: a.Balance, Currency: a.BalanceCurrency}
		}
		if u.HasSpend {
			u.MonthSpend = NumbersMoney{Micros: a.MonthSpend, Currency: a.SpendCurrency}
		}
		out.Accounts = append(out.Accounts, u)
	}
	return out, nil
}

func (s *Service) refreshBalance(ctx context.Context, a db.TelAccount) {
	p, ok := s.providers[a.Provider].(telephony.Accountant)
	if !ok {
		return
	}
	cred, err := s.creds(ctx, a)
	if err != nil {
		return
	}
	b, err := p.Balance(ctx, cred, s.now())
	if err != nil {
		s.log.Warn("numbers balance failed", "account", a.ID, "error", errCode(err))
		return
	}
	spend, cur := int64(-1), ""
	if b.HasSpend {
		spend, cur = max(b.MonthSpend.Micros, 0), telephony.Currency(b.MonthSpend.Currency)
	}
	_ = s.st.Q.TelAccountSetBalance(ctx, db.TelAccountSetBalanceParams{
		Balance: max(b.Balance.Micros, 0), BalanceCurrency: telephony.Currency(b.Balance.Currency), MonthSpend: spend, SpendCurrency: cur,
		BalanceAt: s.now().Unix(), ID: a.ID,
	})
}

func (s *Service) RefreshBalances(ctx context.Context, force bool) {
	accs, err := s.st.Q.TelAccountList(ctx)
	if err != nil {
		return
	}
	for _, a := range accs {
		if ctx.Err() != nil {
			return
		}
		if force || s.now().Sub(time.Unix(a.BalanceAt, 0)) >= balanceEvery {
			s.refreshBalance(ctx, a)
		}
	}
}

func (s *Service) pollCalls(ctx context.Context, a db.TelAccount) {
	p, ok := s.providers[a.Provider].(telephony.CallLister)
	if !ok {
		return
	}
	cred, err := s.creds(ctx, a)
	if err != nil {
		return
	}
	now := s.now()
	since := now.Add(-callsFirst)
	if a.CallsAt > 0 {
		if t := time.Unix(a.CallsAt, 0).Add(-callsOverlap); t.After(since) {
			since = t
		}
	}
	calls, err := p.Calls(ctx, cred, since, now)
	if err != nil {
		s.log.Warn("numbers calls failed", "account", a.ID, "error", errCode(err))
		return
	}
	added := 0
	for i, c := range calls {
		if i == telephony.MaxCalls {
			break
		}
		if s.recordCall(ctx, a.ID, c) {
			added++
		}
	}
	_ = s.st.Q.TelAccountSetCallsAt(ctx, db.TelAccountSetCallsAtParams{CallsAt: now.Unix(), ID: a.ID})
	if added > 0 {
		s.log.Info("calls listed", "account", a.ID, "added", added)
	}
}

func (s *Service) PollCalls(ctx context.Context, force bool) {
	accs, err := s.st.Q.TelAccountList(ctx)
	if err != nil {
		return
	}
	for _, a := range accs {
		if ctx.Err() != nil {
			return
		}
		if force || s.now().Sub(time.Unix(a.CallsAt, 0)) >= callsEvery {
			s.pollCalls(ctx, a)
		}
	}
}

func (s *Service) Release(ctx context.Context, id, confirm string) (NumbersRelease, error) {
	l, err := s.st.Q.TelLineGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return NumbersRelease{}, ErrNotFound
	}
	if err != nil {
		return NumbersRelease{}, err
	}
	if c := strings.TrimSpace(confirm); c == "" || (c != l.Number && telephony.Normalize(c) != l.Number) {
		return NumbersRelease{}, ErrConfirm
	}
	a, err := s.st.Q.TelAccountGet(ctx, l.AccountID)
	if err != nil {
		return NumbersRelease{}, err
	}
	out := NumbersRelease{}
	if r, ok := s.providers[a.Provider].(telephony.Releaser); ok {
		cred, err := s.creds(ctx, a)
		if err != nil {
			return NumbersRelease{}, ErrRelease
		}
		caps := []telephony.Capability{}
		if strings.Contains(l.Caps, `"sms"`) {
			caps = append(caps, telephony.CapSMS)
		}
		if err := r.Release(ctx, cred, telephony.Number{Number: l.Number, RemoteID: l.RemoteID, Caps: caps}); err != nil {
			s.log.Warn("numbers release failed", "line", l.ID, "error", errCode(err))
			return NumbersRelease{}, ErrRelease
		}
		out.Released = true
	} else if err := s.st.Q.TelUnlink(ctx, db.TelUnlinkParams{AccountID: a.ID, Number: l.Number, CreatedAt: s.now().Unix()}); err != nil {
		return NumbersRelease{}, err
	}
	if _, err := s.st.Q.TelLineDelete(ctx, l.ID); err != nil {
		return NumbersRelease{}, err
	}
	s.log.Info("numbers line released", "line", l.ID, "atProvider", out.Released)
	return out, nil
}
