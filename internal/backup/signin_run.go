package backup

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/ids"
)

const (
	signInPrefix = "bs_"
	// mostSignIns go on at once. The oldest one ends for a new one.
	mostSignIns = 4
	// signInStays is how long what the owner allowed waits for a place.
	signInStays = 30 * time.Minute
	oneAnswer   = time.Minute

	signWaiting = "waiting"
	signReady   = "ready"
)

// signIn is one visit of the owner at the page of a cloud. Its grant leaves only with a place.
type signIn struct {
	view   BackupSignIn
	cloud  clouds.Cloud
	client clouds.Client
	own    bool
	asked  clouds.Asked
	grant  clouds.Grant
	// place is one that was signed out.
	place places.Place
	begun time.Time
	end   context.CancelFunc
}

func (p *Popcan) Clouds(context.Context) (BackupClouds, error) {
	out := BackupClouds{Items: []string{}, Own: len(p.o.Clouds) > 0}
	for _, c := range clouds.All {
		if _, ok := p.o.Clients[c]; ok && p.o.Clouds[c] != nil {
			out.Items = append(out.Items, string(c))
		}
	}
	return out, nil
}

// signedPlace is the place a sign-in is for, in use or suggested.
func (p *Popcan) signedPlace(id string) (places.Place, error) {
	pl, err := p.book.Get(id)
	if err == nil {
		return pl, nil
	}
	all := p.book.Suggested()
	if i := slices.IndexFunc(all, func(x places.Place) bool { return x.ID == id }); i >= 0 {
		return all[i], nil
	}
	return pl, err
}

func (p *Popcan) StartSignIn(ctx context.Context, in BackupSignInStart) (BackupSignIn, error) {
	s := &signIn{cloud: clouds.Cloud(in.Cloud), begun: p.s.now()}
	provider := p.o.Clouds[s.cloud]
	if provider == nil {
		return BackupSignIn{}, ErrInvalid
	}
	if in.Place != "" {
		var err error
		if s.place, err = p.signedPlace(in.Place); err != nil {
			return BackupSignIn{}, err
		}
		if s.place.Kind != places.Kind(in.Cloud) {
			return BackupSignIn{}, ErrInvalid
		}
		in.Client, in.ClientSecret = s.place.Client, s.place.ClientSecret.Open()
	}
	if in.Client = strings.TrimSpace(in.Client); in.Client != "" {
		s.client, s.own = clouds.Client{ID: in.Client, Secret: engine.NewSecret(strings.TrimSpace(in.ClientSecret))}, true
	} else if s.client = p.o.Clients[s.cloud]; s.client.ID == "" {
		return BackupSignIn{}, &places.Wrong{Field: "client"}
	}
	ctx, stop := context.WithTimeout(ctx, oneAnswer)
	defer stop()
	var err error
	if s.asked, err = provider.Ask(ctx, s.client); errors.Is(err, clouds.ErrNoClient) {
		return BackupSignIn{}, &places.Wrong{Field: "client"}
	} else if err != nil {
		return BackupSignIn{}, err
	}
	s.view = BackupSignIn{
		ID: ids.New(signInPrefix), Cloud: in.Cloud, State: signWaiting, Page: s.asked.Page, Code: s.asked.Code, Paste: s.asked.Paste, Until: s.asked.Until.Unix(),
	}
	var life context.Context
	life, s.end = context.WithDeadline(p.s.life, s.asked.Until)
	view := s.view
	p.addSignIn(s)
	if !s.asked.Paste {
		p.s.bg.Go(func() { p.poll(life, provider, s) })
	}
	return view, nil
}

func (p *Popcan) addSignIn(s *signIn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tidySignIns()
	for len(p.signs) >= mostSignIns {
		p.signs[0].end()
		p.signs = p.signs[1:]
	}
	p.signs = append(p.signs, s)
}

// tidySignIns wants mu held.
func (p *Popcan) tidySignIns() {
	now := p.s.now()
	p.signs = slices.DeleteFunc(p.signs, func(s *signIn) bool {
		if s.view.State == signWaiting && now.After(s.asked.Until) {
			s.view.State = "expired"
			s.end()
		}
		return now.Sub(s.begun) > signInStays && now.After(s.asked.Until.Add(signInStays))
	})
}

func (p *Popcan) signIn(id string) (*signIn, error) {
	p.tidySignIns()
	i := slices.IndexFunc(p.signs, func(s *signIn) bool { return s.view.ID == id })
	if i < 0 {
		return nil, ErrNotFound
	}
	return p.signs[i], nil
}

// poll asks the cloud at its own pace whether the owner has finished.
func (p *Popcan) poll(ctx context.Context, provider clouds.Provider, s *signIn) {
	defer s.end()
	every := s.asked.Every
	for {
		t := time.NewTimer(every)
		select {
		case <-ctx.Done():
			t.Stop()
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				p.finished(s, clouds.Grant{}, clouds.ErrExpired)
			}
			return
		case <-t.C:
		}
		g, err := provider.Finish(ctx, s.client, s.asked, "")
		switch {
		case errors.Is(err, clouds.ErrSlower):
			every += 5 * time.Second
			continue
		case errors.Is(err, clouds.ErrPending), errors.Is(err, engine.ErrPlaceGone), errors.Is(err, engine.ErrLimited), ctx.Err() != nil:
			continue
		}
		p.finished(s, g, err)
		return
	}
}

// finished notes how a sign-in ended. A place that was signed out takes only its own account.
func (p *Popcan) finished(s *signIn, g clouds.Grant, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s.view.State != signWaiting {
		return
	}
	s.view.Wrong = false
	switch {
	case err == nil:
		s.view.State, s.view.Account, s.grant = signReady, g.Name, g
		s.begun, s.asked.Until = p.s.now(), p.s.now()
		s.view.Until = s.begun.Add(signInStays).Unix()
		if s.place.ID != "" {
			p.regrant(s)
		}
	case errors.Is(err, clouds.ErrCode):
		s.view.Wrong = true
	case errors.Is(err, clouds.ErrDenied):
		s.view.State = "denied"
	case errors.Is(err, clouds.ErrExpired):
		s.view.State = "expired"
	default:
		s.view.State, s.view.Error = "failed", TroubleOf(err)
	}
}

// regrant gives a suggested place its sign-in at once, since nothing else saves one.
func (p *Popcan) regrant(s *signIn) {
	pl := s.place
	pl.Grant, pl.AccountName = s.grant.Refresh, s.grant.Name
	if _, err := p.book.Get(pl.ID); err == nil {
		return
	}
	if s.grant.Account != pl.Account {
		s.view.State, s.view.Error, s.grant = "failed", TroubleRefused, clouds.Grant{}
		return
	}
	if err := p.book.Regrant(pl); err != nil && !errors.Is(err, places.ErrNotFound) {
		s.view.State, s.view.Error = "failed", TroubleOf(err)
	}
}

func (p *Popcan) SignIn(_ context.Context, id string) (BackupSignIn, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, err := p.signIn(id)
	if err != nil {
		return BackupSignIn{}, err
	}
	return s.view, nil
}

func (p *Popcan) SignInCode(ctx context.Context, id, code string) (BackupSignIn, error) {
	p.mu.Lock()
	s, err := p.signIn(id)
	if err != nil {
		p.mu.Unlock()
		return BackupSignIn{}, err
	}
	view, asked := s.view, s.asked
	p.mu.Unlock()
	if view.State != signWaiting {
		return view, nil
	}
	if !view.Paste || strings.TrimSpace(code) == "" {
		return BackupSignIn{}, ErrInvalid
	}
	ctx, stop := context.WithTimeout(ctx, oneAnswer)
	defer stop()
	g, err := p.o.Clouds[s.cloud].Finish(ctx, s.client, asked, code)
	if errors.Is(err, engine.ErrPlaceGone) || errors.Is(err, engine.ErrLimited) || ctx.Err() != nil {
		return BackupSignIn{}, engine.ErrPlaceGone
	}
	p.finished(s, g, err)
	return p.SignIn(ctx, id)
}

// DropSignIn forgets a sign-in here. Taking it back at the cloud could sign out other places of the same account.
func (p *Popcan) DropSignIn(_ context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, err := p.signIn(id)
	if err != nil {
		return err
	}
	s.end()
	p.signs = slices.DeleteFunc(p.signs, func(x *signIn) bool { return x == s })
	return nil
}

// signed puts the sign-in a place names into it. used is called once the place is kept: a sign-in serves one place, but
// one whose test failed can be tried again.
func (p *Popcan) signed(pl *places.Place, id string) (used func(), err error) {
	if id == "" || !pl.Kind.Cloud() {
		return func() {}, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	s, err := p.signIn(id)
	if err != nil || s.view.State != signReady || s.cloud != clouds.Cloud(pl.Kind) {
		return nil, &places.Wrong{Field: "signIn"}
	}
	pl.Grant, pl.Account, pl.AccountName = s.grant.Refresh, s.grant.Account, s.grant.Name
	if s.own {
		pl.Client, pl.ClientSecret = s.client.ID, s.client.Secret
	}
	return func() { _ = p.DropSignIn(context.Background(), id) }, nil
}
