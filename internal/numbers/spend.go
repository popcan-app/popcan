package numbers

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	priceWindow    = 90 * 24 * time.Hour
	backfillWindow = 30 * 24 * time.Hour
	backfillBatch  = 50
	spendKeep      = 395 * 24 * time.Hour
)

type spendTotals struct {
	sent  int64
	money map[string]int64
}

func (s *Service) spendTotals(ctx context.Context) (spendTotals, error) {
	since := s.monthStart().Unix()
	rows, err := s.st.Q.TelSpendByAccount(ctx, since)
	if err != nil {
		return spendTotals{}, err
	}
	accs, err := s.st.Q.TelAccountList(ctx)
	if err != nil {
		return spendTotals{}, err
	}
	type key struct{ account, currency string }
	per := map[key]int64{}
	out := spendTotals{money: map[string]int64{}}
	for _, r := range rows {
		out.sent += r.Sent
		if r.Currency != "" {
			per[key{r.AccountID, r.Currency}] += r.Cost
		}
	}
	for _, a := range accs {
		if a.MonthSpend >= 0 && a.SpendCurrency != "" && a.BalanceAt >= since {
			k := key{a.ID, a.SpendCurrency}
			per[k] = max(per[k], a.MonthSpend)
		}
	}
	for k, v := range per {
		out.money[k.currency] += v
	}
	return out, nil
}

func (s *Service) limits(ctx context.Context) (cents, msgs int) {
	return s.intSetting(ctx, KeyStopAtCents), s.intSetting(ctx, KeyStopAtMessages)
}

func (s *Service) paused(ctx context.Context) bool {
	cents, msgs := s.limits(ctx)
	if cents == 0 && msgs == 0 {
		return false
	}
	t, err := s.spendTotals(ctx)
	if err != nil {
		return true
	}
	if msgs > 0 && t.sent >= int64(msgs) {
		return true
	}
	if cents > 0 {
		for _, v := range t.money {
			if v >= int64(cents)*microsPerCent {
				return true
			}
		}
	}
	return false
}

func (s *Service) knownPrice(ctx context.Context, account string) (telephony.Money, bool) {
	r, err := s.st.Q.TelSpendTopPrice(ctx, db.TelSpendTopPriceParams{AccountID: account, Since: s.now().Add(-priceWindow).Unix()})
	if err != nil {
		return telephony.Money{}, false
	}
	return telephony.Money{Micros: r.Cost, Currency: r.Currency}, true
}

func (s *Service) checkSpend(ctx context.Context, account string) (telephony.Money, error) {
	if s.paused(ctx) {
		return telephony.Money{}, ErrPaused
	}
	est, ok := s.knownPrice(ctx, account)
	if cents, _ := s.limits(ctx); cents > 0 && !ok {
		return telephony.Money{}, ErrPriceUnknown
	}
	return est, nil
}

func (s *Service) reserve(ctx context.Context, l db.TelLine) (string, error) {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	est, err := s.checkSpend(ctx, l.AccountID)
	if err != nil {
		return "", err
	}
	id := ids.New("tx_")
	if err := s.st.Q.TelSpendReserve(ctx, db.TelSpendReserveParams{
		ID: id, AccountID: l.AccountID, LineID: l.ID, At: s.now().Unix(), Cost: est.Micros, Currency: est.Currency,
	}); err != nil {
		return "", err
	}
	return id, nil
}

func (s *Service) settle(ctx context.Context, id string, m telephony.Message) {
	p := db.TelSpendSettleParams{ID: id, RemoteID: textcap.Line(m.RemoteID, 64), Estimated: 1}
	if c := telephony.Currency(m.Cost.Currency); c != "" {
		p.Cost, p.Currency, p.Estimated = m.Cost.Abs().Micros, c, 0
	} else if r, err := s.st.Q.TelSpendGet(ctx, id); err == nil {
		p.Cost, p.Currency = r.Cost, r.Currency
	}
	if err := s.st.Q.TelSpendSettle(ctx, p); err != nil {
		s.log.Warn("numbers spend not settled", "spend", id)
	}
}

type priceSource struct {
	p    telephony.PriceLookup
	cred telephony.Credentials
	ok   bool
}

func (s *Service) priceSource(ctx context.Context, account string) *priceSource {
	src := &priceSource{}
	a, err := s.st.Q.TelAccountGet(ctx, account)
	if err != nil {
		return src
	}
	if src.p, src.ok = s.providers[a.Provider].(telephony.PriceLookup); src.ok {
		src.cred, err = s.creds(ctx, a)
		src.ok = err == nil
	}
	return src
}

func (s *Service) BackfillPrices(ctx context.Context) {
	rows, err := s.st.Q.TelSpendUnpriced(ctx, db.TelSpendUnpricedParams{Since: s.now().Add(-backfillWindow).Unix(), Lim: backfillBatch})
	if err != nil {
		return
	}
	sources := map[string]*priceSource{}
	priced := 0
	for _, r := range rows {
		if ctx.Err() != nil {
			return
		}
		src, seen := sources[r.AccountID]
		if !seen {
			src = s.priceSource(ctx, r.AccountID)
			sources[r.AccountID] = src
		}
		if !src.ok {
			continue
		}
		m, ok, err := src.p.Price(ctx, src.cred, r.RemoteID)
		if errors.Is(err, telephony.ErrInvalid) {
			continue
		}
		if err != nil {
			s.log.Warn("numbers price lookup failed", "account", r.AccountID, "error", errCode(err))
			src.ok = false
			continue
		}
		c := telephony.Currency(m.Currency)
		if !ok || c == "" {
			continue
		}
		if s.st.Q.TelSpendPrice(ctx, db.TelSpendPriceParams{Cost: m.Abs().Micros, Currency: c, ID: r.ID}) == nil {
			priced++
		}
	}
	if priced > 0 {
		s.log.Info("numbers prices filled in", "count", priced)
	}
}

func (s *Service) sweepSpend(ctx context.Context) {
	_ = s.st.Q.TelGoneSweep(ctx, s.now().Add(-telephony.Relisted).Unix())
	_ = s.st.Q.TelSpendSweep(ctx, s.now().Add(-spendKeep).Unix())
}

func moneyList(m map[string]int64) []NumbersMoney {
	out := make([]NumbersMoney, 0, len(m))
	for c, v := range m {
		if c != "" && v > 0 {
			out = append(out, NumbersMoney{Micros: v, Currency: c})
		}
	}
	slices.SortFunc(out, func(a, b NumbersMoney) int { return cmp.Compare(a.Currency, b.Currency) })
	return out
}
