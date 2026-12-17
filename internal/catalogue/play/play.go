// Package play is Google Play as Popcan Store on the phone sees it.
package play

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/catalogue/storetext"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	ID   = "play"
	Name = "Google Play"

	lookupWait = 100 * time.Second
	quickWait  = 10 * time.Second
	knownFor   = 30 * time.Second
	freshFor   = 5 * time.Minute
	listFor    = 30 * time.Minute
	restFor    = time.Minute
	maxLists   = 32
	maxPages   = 64
	maxApps    = 200
	maxListed  = 500
	maxAsks    = 3
	atOnce     = 2
)

type Phone interface {
	Do(ctx context.Context, f func(*deviceapi.Client) error) error
	// Apart is Do on a connection that nobody waits behind.
	Apart(ctx context.Context, f func(*deviceapi.Client) error) error
	Subscribe(ctx context.Context) (<-chan deviceapi.Event, func(), error)
}

type Options struct {
	Phone Phone
	// Ready says why the store may not or cannot be asked now, empty when it can. It is asked before every use.
	Ready func(ctx context.Context) catalogue.Reason
	Now   func() time.Time
	Log   *slog.Logger
	// Poll is how often an install is looked at.
	Poll time.Duration
}

type list struct {
	mu    sync.Mutex
	query string
	at    time.Time
	items []catalogue.Entry
	next  string
}

type reviewPage struct{ pkg, page string }

type seenApp struct {
	app deviceapi.StoreApp
	at  time.Time
}

type Source struct {
	o     Options
	slots chan struct{}

	mu      sync.Mutex
	lists   map[string]*list
	order   []string
	pages   map[string]reviewPage
	turns   []string
	apps    map[string]seenApp
	mode    string
	reviews bool
	known   time.Time
	rest    time.Time
	// turn counts the Resets, so that an answer from before one is not kept.
	turn int
}

func New(o Options) *Source {
	if o.Poll <= 0 {
		o.Poll = 2 * time.Second
	}
	s := &Source{o: o, slots: make(chan struct{}, atOnce)}
	s.Reset()
	return s
}

// Reset forgets what Google answered, since another account or another phone gets other answers.
func (s *Source) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.turn++
	s.lists, s.order, s.pages, s.turns, s.apps, s.known, s.rest = map[string]*list{}, nil, map[string]reviewPage{}, nil, map[string]seenApp{}, time.Time{}, time.Time{}
}

// reasonOf is what a code of the store means for somebody who wants to look something up.
func reasonOf(code string) (catalogue.Reason, bool) {
	switch code {
	case "mode_required", "account_required", "account_unknown", "consent_required", "sign_in_required", "sign_in_failed":
		return catalogue.ReasonSignedOut, true
	case "rate_limited":
		return catalogue.ReasonLimited, true
	case "network", "timeout":
		return catalogue.ReasonUnreachable, true
	case "unsupported", "unknown_method":
		return catalogue.ReasonUnsupported, true
	case "rejected", "busy":
		return catalogue.ReasonLoading, true
	case "not_ready":
		return catalogue.ReasonPhoneOff, true
	}
	return "", false
}

// problem keeps to itself what the phone said.
func problem(err error) error {
	if _, ok := errors.AsType[*catalogue.UnavailableError](err); ok || err == nil {
		return err
	}
	code := deviceapi.Code(err)
	if r, ok := reasonOf(code); ok {
		return catalogue.Unavailable(r)
	}
	switch {
	case code == "not_found":
		return catalogue.ErrNotFound
	case code == "bad_params", errors.Is(err, deviceapi.ErrInvalid):
		return catalogue.ErrInvalid
	case code != "", errors.Is(err, deviceapi.ErrProtocol):
		return catalogue.Unavailable(catalogue.ReasonBroken)
	case errors.Is(err, context.DeadlineExceeded):
		return catalogue.Unavailable(catalogue.ReasonUnreachable)
	}
	return catalogue.Unavailable(catalogue.ReasonPhoneOff)
}

func (s *Source) resting() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.o.Now().Before(s.rest)
}

// lookup asks Google through the phone. After Google asked for less, nothing is asked for a while.
func (s *Source) lookup(ctx context.Context, wait time.Duration, f func(context.Context, *deviceapi.Client) error) error {
	if r := s.o.Ready(ctx); r != "" {
		return catalogue.Unavailable(r)
	}
	if s.resting() {
		return catalogue.Unavailable(catalogue.ReasonLimited)
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return catalogue.Unavailable(catalogue.ReasonLoading)
	}
	if r := s.o.Ready(ctx); r != "" {
		return catalogue.Unavailable(r)
	}
	err := s.o.Phone.Apart(ctx, func(c *deviceapi.Client) error { return f(ctx, c) })
	if deviceapi.Code(err) == "rate_limited" {
		s.pause()
	}
	return err
}

func (s *Source) pause() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rest = s.o.Now().Add(restFor)
}

func (s *Source) quick(ctx context.Context, f func(context.Context, *deviceapi.Client) error) error {
	ctx, cancel := context.WithTimeout(ctx, quickWait)
	defer cancel()
	return s.o.Phone.Do(ctx, func(c *deviceapi.Client) error { return f(ctx, c) })
}

// state says how the store speaks to Google and whether it has reviews, which the phone knows without asking anybody.
func (s *Source) state(ctx context.Context) (mode string, reviews bool, why catalogue.Reason) {
	if r := s.o.Ready(ctx); r != "" {
		return "", false, r
	}
	s.mu.Lock()
	mode, reviews, fresh := s.mode, s.reviews, s.o.Now().Sub(s.known) < knownFor
	turn := s.turn
	s.mu.Unlock()
	if !fresh {
		err := s.quick(ctx, func(ctx context.Context, c *deviceapi.Client) error {
			st, err := c.StoreAuth(ctx)
			if err != nil {
				return err
			}
			mode = st.Mode
			reviews, err = c.StoreHasReviews(ctx)
			return err
		})
		if u, ok := errors.AsType[*catalogue.UnavailableError](problem(err)); ok {
			return "", false, u.Reason
		}
		s.mu.Lock()
		if s.turn == turn {
			s.mode, s.reviews, s.known = mode, reviews, s.o.Now()
		}
		s.mu.Unlock()
	}
	if mode == deviceapi.StoreNone || mode == "" {
		return mode, reviews, catalogue.ReasonSignedOut
	}
	return mode, reviews, ""
}

func (s *Source) Info(ctx context.Context) catalogue.Info {
	in := catalogue.Info{ID: ID, Kind: catalogue.KindPlay, Name: Name}
	_, in.Reviews, in.Reason = s.state(ctx)
	if in.Reason == "" && s.resting() {
		in.Reason = catalogue.ReasonLimited
	}
	in.Available = in.Reason == ""
	return in
}

func picture(raw string) catalogue.Picture {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Port() != "" {
		return catalogue.Picture{}
	}
	for _, h := range []string{".googleusercontent.com", ".ggpht.com"} {
		if strings.HasSuffix(strings.ToLower(u.Hostname()), h) {
			return catalogue.Picture{URL: raw}
		}
	}
	return catalogue.Picture{}
}

func flat(src string, most int) string {
	parts := []string{}
	for _, b := range storetext.Blocks(src, most) {
		parts = append(parts, b.Text)
	}
	return textcap.Line(strings.Join(parts, " "), most)
}

func entry(a deviceapi.StoreApp) catalogue.Entry {
	e := catalogue.Entry{
		ID: a.Package, Source: ID, Package: a.Package, Name: cmp.Or(a.Name, a.Package), Summary: flat(a.Summary, 500), Developer: a.Developer, Icon: picture(a.Icon), Rating: a.Rating,
		Downloads: a.Downloads, Price: &catalogue.Price{Free: a.Free}, Size: a.Size, Warnings: []string{},
	}
	if e.Downloads != "" && !strings.HasSuffix(e.Downloads, "+") {
		e.Downloads += "+"
	}
	if !a.Free {
		e.Price.Amount = a.Price
	}
	return e
}

// Search answers nothing to an empty text: the store has no list to show for it.
func (s *Source) Search(ctx context.Context, q catalogue.Query) (catalogue.Page, error) {
	if !textcap.Valid(q.Text, catalogue.MaxQuery) {
		return catalogue.Page{}, catalogue.ErrInvalid
	}
	if _, _, why := s.state(ctx); why != "" {
		return catalogue.Page{}, catalogue.Unavailable(why)
	}
	text := textcap.Line(q.Text, catalogue.MaxQuery)
	if text == "" {
		if q.Page != "" {
			return catalogue.Page{}, catalogue.ErrInvalid
		}
		return catalogue.Page{Items: []catalogue.Entry{}}, nil
	}
	id, l, from, err := s.list(text, q.Page)
	if err != nil {
		return catalogue.Page{}, err
	}
	size := min(cmp.Or(max(q.Size, 0), 20), catalogue.MaxPage)
	l.mu.Lock()
	defer l.mu.Unlock()
	for n := 0; n < maxAsks && len(l.items) < from+size && (l.next != "" || l.at.IsZero()); n++ {
		if err := s.more(ctx, l); err != nil {
			if len(l.items) > from {
				break
			}
			return catalogue.Page{}, problem(err)
		}
	}
	if from > len(l.items) {
		return catalogue.Page{}, catalogue.ErrInvalid
	}
	end := min(from+size, len(l.items))
	out := catalogue.Page{Items: slices.Clone(l.items[from:end])}
	if out.Items == nil {
		out.Items = []catalogue.Entry{}
	}
	if end < len(l.items) || l.next != "" {
		out.Next = id + "." + strconv.Itoa(end)
	}
	return out, nil
}

func (s *Source) more(ctx context.Context, l *list) error {
	var found deviceapi.StoreFound
	if err := s.lookup(ctx, lookupWait, func(ctx context.Context, c *deviceapi.Client) error {
		var err error
		found, err = c.StoreSearch(ctx, l.query, l.next)
		return err
	}); err != nil {
		return err
	}
	if l.at.IsZero() {
		l.at = s.o.Now()
	}
	was := l.next
	l.next = found.Next
	for _, a := range found.Apps {
		if !slices.ContainsFunc(l.items, func(e catalogue.Entry) bool { return e.ID == a.Package }) {
			l.items = append(l.items, entry(a))
		}
	}
	if len(l.items) >= maxListed || l.next == was {
		l.next = ""
	}
	return nil
}

// list is the answer a page belongs to. The first page of a search made a moment ago is taken from it.
func (s *Source) list(query, page string) (string, *list, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.o.Now()
	if page != "" {
		id, at, _ := strings.Cut(page, ".")
		n, err := strconv.Atoi(at)
		l := s.lists[id]
		if err != nil || n < 0 || l == nil || l.query != query {
			return "", nil, 0, catalogue.ErrInvalid
		}
		return id, l, n, nil
	}
	s.order = slices.DeleteFunc(s.order, func(id string) bool {
		l := s.lists[id]
		if !l.mu.TryLock() {
			return false
		}
		defer l.mu.Unlock()
		old := !l.at.IsZero() && now.Sub(l.at) > listFor
		if old {
			delete(s.lists, id)
		}
		return old
	})
	for _, id := range s.order {
		l := s.lists[id]
		if l.query != query {
			continue
		}
		if !l.mu.TryLock() {
			return id, l, 0, nil
		}
		fresh := l.at.IsZero() || now.Sub(l.at) < freshFor
		l.mu.Unlock()
		if fresh {
			return id, l, 0, nil
		}
	}
	id, l := ids.New("ps"), &list{query: query}
	s.lists[id], s.order = l, append(s.order, id)
	if len(s.order) > maxLists {
		delete(s.lists, s.order[0])
		s.order = s.order[1:]
	}
	return id, l, 0, nil
}

// details asks for one app, also again when fresh.
func (s *Source) details(ctx context.Context, pkg string, fresh bool) (deviceapi.StoreApp, error) {
	s.mu.Lock()
	seen, ok := s.apps[pkg]
	turn := s.turn
	s.mu.Unlock()
	if ok && !fresh && s.o.Now().Sub(seen.at) < freshFor {
		return seen.app, nil
	}
	var found []deviceapi.StoreApp
	if err := s.lookup(ctx, lookupWait, func(ctx context.Context, c *deviceapi.Client) error {
		var err error
		found, err = c.StoreDetails(ctx, []string{pkg})
		return err
	}); err != nil {
		return deviceapi.StoreApp{}, problem(err)
	}
	if len(found) == 0 {
		return deviceapi.StoreApp{}, catalogue.ErrNotFound
	}
	s.mu.Lock()
	if len(s.apps) >= maxApps {
		clear(s.apps)
	}
	if s.turn == turn {
		s.apps[pkg] = seenApp{found[0], s.o.Now()}
	}
	s.mu.Unlock()
	return found[0], nil
}

func (s *Source) App(ctx context.Context, id string) (catalogue.App, error) {
	mode, _, why := s.state(ctx)
	if why != "" {
		return catalogue.App{}, catalogue.Unavailable(why)
	}
	if !deviceapi.ValidPackage(id) {
		return catalogue.App{}, catalogue.ErrNotFound
	}
	a, err := s.details(ctx, id, false)
	if err != nil {
		return catalogue.App{}, err
	}
	return page(a, mode), nil
}

// hindrance says why Play does not let this phone have the app.
func hindrance(a deviceapi.StoreApp, mode string) string {
	switch {
	case a.Restriction == "unavailable_unless_purchased", !a.Free && mode == deviceapi.StoreAnonymous:
		return "paid"
	case !a.Available:
		switch a.Restriction {
		case "unavailable_country", "unavailable_country_or_carrier":
			return "country"
		case "unavailable_device_hardware", "unavailable_device_carrier":
			return "device"
		case "unavailable_removed", "unavailable_discontinued", "blacklisted":
			return "removed"
		}
		return "other"
	case a.VersionCode < 1:
		return "no-version"
	}
	return ""
}

func page(a deviceapi.StoreApp, mode string) catalogue.App {
	out := catalogue.App{
		Entry: entry(a), Description: storetext.Blocks(a.Description, 8000), WhatsNew: storetext.Blocks(a.Changes, 2000), Screenshots: []catalogue.Picture{}, AntiFeatures: []catalogue.AntiFeature{},
		Categories: []string{}, DataSafety: []catalogue.DataUse{}, Versions: []catalogue.Version{}, NotInstallable: hindrance(a, mode), Ads: a.Ads,
		Links: catalogue.Links{Website: storetext.Link(a.Contact.Website), Privacy: storetext.Link(a.PrivacyPolicy), Store: "https://play.google.com/store/apps/details?id=" + a.Package},
		By:    catalogue.Developer{Name: a.Developer, Email: a.Contact.Email, Website: storetext.Link(a.Contact.Website), Address: a.Contact.Address},
	}
	out.Installable = out.NotInstallable == ""
	if a.Category != "" {
		out.Categories = append(out.Categories, a.Category)
	}
	for _, raw := range a.Screenshots {
		if p := picture(raw); p.URL != "" {
			out.Screenshots = append(out.Screenshots, p)
		}
	}
	if a.Rating > 0 {
		out.Ratings = &catalogue.Rating{Average: a.Rating, Count: a.Ratings}
		if a.Stars != nil {
			out.Ratings.Stars = *a.Stars
		}
	}
	if out.AgeRating = a.Age.Title; out.AgeRating != "" && a.Age.Reason != "" {
		out.AgeRating = textcap.Line(a.Age.Title+" · "+a.Age.Reason, 500)
	}
	if a.Ads != nil || a.InAppPurchases != "" {
		out.InAppPurchases = &a.InAppPurchases
	}
	if d := a.Data; d != nil {
		for kind, part := range map[string]*deviceapi.StoreDataPart{"shared": d.Shared, "collected": d.Collected} {
			if part == nil {
				continue
			}
			for _, i := range part.Items {
				out.DataSafety = append(out.DataSafety, catalogue.DataUse{Kind: kind, Name: i.Name, Purpose: i.Purpose, Optional: i.Optional})
			}
		}
		slices.SortStableFunc(out.DataSafety, func(a, b catalogue.DataUse) int { return strings.Compare(b.Kind, a.Kind) })
		for _, x := range d.Security {
			out.DataSafety = append(out.DataSafety, catalogue.DataUse{Kind: "security", Name: x})
		}
	}
	if t, err := time.Parse("Jan 2, 2006", a.Updated); err == nil && t.Unix() > 0 {
		out.Updated = t.Unix()
	}
	if a.VersionCode > 0 {
		v := catalogue.Version{
			Code: a.VersionCode, Name: a.VersionName, Added: out.Updated, Size: a.Size, ABIs: []string{}, Signers: append([]string{}, a.Signers...), Permissions: append([]string{}, a.Permissions...),
			Fits: a.Available, Suggested: out.Installable, WhatsNew: out.WhatsNew,
		}
		out.Versions = append(out.Versions, v)
	}
	return out
}

func (s *Source) Reviews(ctx context.Context, id, page string) (catalogue.ReviewPage, error) {
	_, has, why := s.state(ctx)
	switch {
	case why != "":
		return catalogue.ReviewPage{}, catalogue.Unavailable(why)
	case !has:
		return catalogue.ReviewPage{}, catalogue.ErrNoReviews
	case !deviceapi.ValidPackage(id):
		return catalogue.ReviewPage{}, catalogue.ErrNotFound
	}
	next := ""
	if page != "" {
		s.mu.Lock()
		p, ok := s.pages[page]
		s.mu.Unlock()
		if !ok || p.pkg != id {
			return catalogue.ReviewPage{}, catalogue.ErrInvalid
		}
		next = p.page
	}
	var got deviceapi.StoreReviews
	if err := s.lookup(ctx, lookupWait, func(ctx context.Context, c *deviceapi.Client) error {
		var err error
		got, err = c.StoreReviews(ctx, id, next)
		return err
	}); err != nil {
		return catalogue.ReviewPage{}, problem(err)
	}
	out := catalogue.ReviewPage{Items: []catalogue.Review{}}
	for _, r := range got.Reviews {
		out.Items = append(out.Items, catalogue.Review{Author: r.Author, Stars: r.Stars, At: r.Time / 1000, Text: r.Text, Reply: r.Reply, Helpful: r.Helpful})
	}
	if got.Next != "" && got.Next != next {
		out.Next = ids.New("pr")
		s.mu.Lock()
		s.pages[out.Next], s.turns = reviewPage{id, got.Next}, append(s.turns, out.Next)
		if len(s.turns) > maxPages {
			delete(s.pages, s.turns[0])
			s.turns = s.turns[1:]
		}
		s.mu.Unlock()
	}
	return out, nil
}
