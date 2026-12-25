// Package publish makes pages of the workspace public: what is published, the links that open it, and the handler that
// answers visitors.
package publish

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrNotFound  = errors.New("there is no such page")
	ErrNoLink    = errors.New("there is no such link")
	ErrNoAddress = errors.New("set an address for published pages in Settings first")
	ErrChanged   = errors.New("the page changed meanwhile; look at it again before you publish it")
	ErrUnseen    = errors.New("open the preview of this version first; it may have changed since you looked at it")
	ErrWarning   = errors.New("accept the warning first")
	ErrPrivate   = errors.New("publish the page first")
	ErrTaken     = errors.New("another link has this name")
	ErrInvalid   = errors.New("this link is not valid")
	ErrTooMany   = errors.New("this page has too many links; remove one first")
	ErrWaiting   = errors.New("an update waits for you; name its version to put it online with this step")
	ErrStorage   = errors.New("publish: could not be saved")
)

const (
	KindSecret   = "secret"
	KindReadable = "readable"

	// SecretLife is how long a secret link lives when nobody says otherwise.
	SecretLife = 7 * 24 * time.Hour

	MaxLinks    = 20
	previewLife = time.Hour
	maxPreviews = 16
	keyBytes    = 32

	secretRoot  = "s"
	previewRoot = "p"
)

var validPath = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,47}$`)

type SharedFunction struct {
	Name    string   `json:"name"`
	Needs   []string `json:"needs"`
	Hosts   []string `json:"hosts" doc:"The sites it may reach"`
	Mutates bool     `json:"mutates"`
	Sends   bool     `json:"sends" doc:"It counts as mutates only because it sends messages: it may not write anything the page keeps and reaches no site"`
}

type SharedLink struct {
	ID      string `json:"id"`
	Kind    string `json:"kind" enum:"secret,readable" doc:"secret: opens for whoever has the link; readable: a name everybody can guess"`
	URL     string `json:"url,omitempty" doc:"Of a readable link always, of a secret one only in the answer that makes it"`
	Created int64  `json:"created"`
	Expires int64  `json:"expires,omitempty" doc:"Missing when it has no end"`
	Ended   bool   `json:"ended"`
}

type SharedPage struct {
	Name            string           `json:"name"`
	Title           string           `json:"title"`
	Description     string           `json:"description,omitempty"`
	Version         string           `json:"version" doc:"The version in the workspace, which publishing names"`
	Built           int64            `json:"built"`
	Shared          []string         `json:"shared" doc:"Names of values that the visitors' half and the server's half both hold: every visitor can read them"`
	Functions       []SharedFunction `json:"functions" doc:"What every visitor may call, with its rights"`
	Published       int64            `json:"published,omitempty" doc:"When the version visitors get was published; missing while the page is private"`
	NewNeeds        []string         `json:"newNeeds" doc:"What the version in the workspace may use and the published one may not"`
	NewHosts        []string         `json:"newHosts" doc:"The sites it may reach and the published one may not"`
	NewMutates      []string         `json:"newMutates" doc:"Functions of the version in the workspace that change data or send, and did not in the published one"`
	Previewed       bool             `json:"previewed" doc:"The owner opened the preview of this version, so it can be published"`
	Changed         bool             `json:"changed" doc:"The workspace holds another version than visitors get"`
	CannotSend      bool             `json:"cannotSend" doc:"The version in the workspace sends mail or SMS, and the owner's answers let nothing out without asking. A visitor's call cannot wait for that, so each such call fails"`
	Ask             bool             `json:"ask" doc:"The owner is asked before each update. Off, a later version that wants nothing new goes online by itself"`
	Waiting         string           `json:"waiting,omitempty" enum:"update,rights" doc:"The version in the workspace waits for the owner: update because ask is on, rights because it wants more than was accepted or newly asks visitors for a password or a card number. Visitors get the published one meanwhile"`
	NewFunctions    []string         `json:"newFunctions" doc:"Functions of the version in the workspace that the published one does not have, or that may do more than there"`
	Unasked         []string         `json:"unasked" doc:"Bookings of the version in the workspace that go into the calendar without the owner's yes"`
	NewUnasked      []string         `json:"newUnasked" doc:"Those of unasked that the published version does not have"`
	SecretFields    bool             `json:"secretFields" doc:"Its code has a field for a password or a card number"`
	Accepted        []SharedFunction `json:"accepted" doc:"Functions of the version visitors get. Empty while the page is private"`
	AcceptedUnasked []string         `json:"acceptedUnasked" doc:"Bookings of the version visitors get that go into the calendar without the owner's yes"`
	NewSecret       bool             `json:"newSecret" doc:"The version in the workspace asks for a password or a card number, and the published one does not ask for that"`
	Links           []SharedLink     `json:"links"`
}

type SharedPages struct {
	Address string       `json:"address,omitempty" doc:"Where published pages are; missing while they have no address. A name under .localhost opens on the owner's computer only"`
	Pages   []SharedPage `json:"pages"`
}

type SharedLinkInput struct {
	Kind string `json:"kind" enum:"secret,readable"`
	Path string `json:"path,omitempty" maxLength:"48" doc:"The name in a readable link: a-z, 0-9 and hyphens, 2 to 48 characters"`
	Days *int   `json:"days,omitempty" minimum:"0" maximum:"3650" doc:"How long it works, 0 without an end. By default 7 for a secret link and 0 for a readable one"`
}

type Pages interface {
	Get(ctx context.Context, name string) (publicpage.Page, error)
}

type Store interface {
	Tx(ctx context.Context, fn func(q *db.Queries) error) error
}

// Bookings serves the pages of single bookings (bookings.Service).
type Bookings interface {
	Serve(w http.ResponseWriter, r *http.Request, key, rest string) (bool, error)
}

type Deps struct {
	Q     *db.Queries
	Store Store
	Pages Pages
	// Origin is the address of published pages, empty while there is none.
	Origin func(ctx context.Context) string
	Now    func() time.Time
	// Sends says whether the owner's answer lets mail and SMS out without asking.
	Sends func(ctx context.Context) bool
	// Bookings may be nil.
	Bookings Bookings
	// Desk may be nil.
	Desk Desk
}

type preview struct {
	hash string
	page publicpage.Page
	ends time.Time
}

type Service struct {
	d  Deps
	mu sync.Mutex
	// following keeps two passes from asking twice.
	following sync.Mutex
	previews  []preview
	// seen is the version of each page the owner opened last.
	seen   map[string]string
	lists  Lists
	limits SendLimits
	salt   []byte
	opens  opens
}

func New(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{d: d, seen: map[string]string{}, salt: newSalt()}
}

func newKey() (key, hash string) {
	b := make([]byte, keyBytes)
	_, _ = rand.Read(b)
	key = base64.RawURLEncoding.EncodeToString(b)
	return key, hashOf(key)
}

func hashOf(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func (s *Service) List(ctx context.Context) (SharedPages, error) {
	out := SharedPages{Address: s.d.Origin(ctx), Pages: []SharedPage{}}
	rows, err := s.d.Q.ListPublishable(ctx)
	if err != nil {
		return out, ErrStorage
	}
	links, err := s.d.Q.ListPageLinks(ctx)
	if err != nil {
		return out, ErrStorage
	}
	by := map[string][]SharedLink{}
	for _, l := range links {
		by[l.Page] = append(by[l.Page], s.linkOf(l, out.Address))
	}
	for _, r := range rows {
		p := SharedPage{
			Name: r.Name, Title: r.Title, Description: r.Description, Version: r.Version, Built: r.BuiltAt, Shared: []string{}, NewNeeds: []string{}, NewHosts: []string{}, NewMutates: []string{}, Previewed: s.saw(r.Name, r.Version),
			Published: r.PublishedAt, Changed: r.PublishedAt > 0 && r.PublishedVersion != r.Version, Links: append([]SharedLink{}, by[r.Name]...),
		}
		p.Ask, p.SecretFields, p.NewFunctions, p.NewUnasked = r.Ask == 1, r.SecretFields == 1, []string{}, []string{}
		now, nerr := allowedOf(r.Functions, r.Hosts, r.Bookings)
		public, perr := allowedOf(r.PublishedFunctions, r.PublishedHosts, r.PublishedBookings)
		if errors.Join(nerr, perr, json.Unmarshal([]byte(r.Shared), &p.Shared)) != nil {
			return out, ErrStorage
		}
		p.Unasked, p.AcceptedUnasked = now.unasked(), public.unasked()
		p.Functions, p.Accepted = now.shared(), public.shared()
		p.CannotSend = s.cannotSend(ctx, now.Functions)
		if p.Changed {
			p.NewNeeds, p.NewHosts = more(allRights(public.Functions, public.Hosts), allRights(now.Functions, now.Hosts))
			p.NewMutates, p.NewFunctions, p.NewUnasked = newMutates(public.Functions, now.Functions), public.newFunctions(now), public.newUnasked(now)
			if p.SecretFields {
				if p.NewSecret, err = s.newSecret(ctx, r.Name, r.PublishedVersion); err != nil {
					return out, err
				}
			}
			p.Waiting = waits(p.Ask, public.covers(now) && !p.NewSecret)
		}
		out.Pages = append(out.Pages, p)
	}
	return out, nil
}

func (a allowed) shared() []SharedFunction {
	out := make([]SharedFunction, 0, len(a.Functions))
	for _, f := range a.Functions {
		may := skills.PageRights(f, a.Hosts)
		out = append(out, SharedFunction{Name: f.Name, Needs: may.Needs, Hosts: may.Hosts, Mutates: may.Mutates, Sends: onlySends(f)})
	}
	return out
}

func (s *Service) newSecret(ctx context.Context, name, published string) (bool, error) {
	p, err := s.page(ctx, name)
	if err != nil {
		return false, err
	}
	script, err := s.d.Q.PublishedScript(ctx, db.PublishedScriptParams{Name: name, Version: published})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, ErrStorage
	}
	fresh, err := asksNew(p, script)
	if err != nil {
		return false, ErrStorage
	}
	return fresh, nil
}

// cannotSend says that a page has functions that send and the owner's answers stop every message of theirs.
func (s *Service) cannotSend(ctx context.Context, fns []scripthost.FnSpec) bool {
	return s.d.Sends != nil && slices.ContainsFunc(fns, sends) && !s.d.Sends(ctx)
}

func (s *Service) linkOf(r db.PageLink, origin string) SharedLink {
	l := SharedLink{ID: r.ID, Kind: KindSecret, Created: r.CreatedAt, Expires: r.ExpiresAt, Ended: r.ExpiresAt > 0 && r.ExpiresAt <= s.d.Now().Unix()}
	if r.Path != "" {
		l.Kind = KindReadable
		if origin != "" {
			l.URL = origin + "/" + r.Path
		}
	}
	return l
}

// Publish gives visitors the version the owner saw, and makes a link when one is asked for. Links from before stay, and so
// does the choice about later updates unless ask says another.
func (s *Service) Publish(ctx context.Context, name, version string, understood bool, ask *bool, in *SharedLinkInput) (*SharedLink, error) {
	if !understood {
		return nil, ErrWarning
	}
	if s.d.Origin(ctx) == "" {
		return nil, ErrNoAddress
	}
	s.following.Lock()
	defer s.following.Unlock()
	p, err := s.page(ctx, name)
	if err != nil {
		return nil, err
	}
	if p.Version != version {
		return nil, ErrChanged
	}
	if !s.saw(name, version) {
		return nil, ErrUnseen
	}
	row, err := s.published(p)
	if err != nil {
		return nil, err
	}
	if _, limits := s.opened(); limits != nil {
		most := PageSends
		day := sendlimits.SendLimits{Day: &most}
		if limits.SetTask(ctx, listOf(name), sendlimits.SendLimitSet{SMS: day, Mail: day}) != nil {
			return nil, ErrStorage
		}
	}
	var link *SharedLink
	settled := ""
	err = s.d.Store.Tx(ctx, func(q *db.Queries) error {
		was, err := q.PublishedState(ctx, name)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		row.Ask, settled = was.Ask, was.AskedItem
		if ask != nil {
			row.Ask = flag(*ask)
		}
		if err := s.replace(ctx, q, row); err != nil {
			return err
		}
		if err := q.SetPageAsked(ctx, db.SetPageAskedParams{Name: name}); err != nil || in == nil {
			return err
		}
		link, err = s.add(ctx, q, name, *in)
		return err
	})
	if err == nil {
		s.settle(ctx, settled)
	}
	return link, stored(err)
}

// stored keeps errors with a meaning for the owner and hides those of the database.
func stored(err error) error {
	for _, known := range []error{nil, ErrNotFound, ErrNoLink, ErrChanged, ErrPrivate, ErrTaken, ErrInvalid, ErrTooMany, ErrWaiting} {
		if errors.Is(err, known) {
			return known
		}
	}
	return ErrStorage
}

func (s *Service) Link(ctx context.Context, name string, in SharedLinkInput) (*SharedLink, error) {
	if s.d.Origin(ctx) == "" {
		return nil, ErrNoAddress
	}
	var link *SharedLink
	err := s.d.Store.Tx(ctx, func(q *db.Queries) error {
		n, err := q.IsPublished(ctx, name)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrPrivate
		}
		link, err = s.add(ctx, q, name, in)
		return err
	})
	return link, stored(err)
}

func (s *Service) add(ctx context.Context, q *db.Queries, page string, in SharedLinkInput) (*SharedLink, error) {
	now := s.d.Now()
	if err := q.DropEndedPageLinks(ctx, now.Unix()); err != nil {
		return nil, err
	}
	n, err := q.CountPageLinks(ctx, page)
	if err != nil {
		return nil, err
	}
	if n >= MaxLinks {
		return nil, ErrTooMany
	}
	row := db.AddPageLinkParams{ID: ids.New("pl_"), Page: page, CreatedAt: now.Unix()}
	life, address := time.Duration(0), ""
	switch in.Kind {
	case KindSecret:
		if in.Path != "" {
			return nil, ErrInvalid
		}
		life = SecretLife
		address, row.KeyHash = newKey()
		address = secretRoot + "/" + address
	case KindReadable:
		if !validPath.MatchString(in.Path) {
			return nil, ErrInvalid
		}
		taken, err := q.PathTaken(ctx, in.Path)
		if err != nil {
			return nil, err
		}
		if taken > 0 {
			return nil, ErrTaken
		}
		address, row.Path = in.Path, in.Path
	default:
		return nil, ErrInvalid
	}
	if in.Days != nil {
		if *in.Days < 0 || *in.Days > 3650 {
			return nil, ErrInvalid
		}
		life = time.Duration(*in.Days) * 24 * time.Hour
	}
	if life > 0 {
		row.ExpiresAt = now.Add(life).Unix()
	}
	if err := q.AddPageLink(ctx, row); err != nil {
		return nil, err
	}
	return &SharedLink{ID: row.ID, Kind: in.Kind, URL: s.d.Origin(ctx) + "/" + address, Created: row.CreatedAt, Expires: row.ExpiresAt}, nil
}

func (s *Service) Unlink(ctx context.Context, name, id string) error {
	n, err := s.d.Q.DeletePageLink(ctx, db.DeletePageLinkParams{ID: id, Page: name})
	if err != nil {
		return ErrStorage
	}
	if n == 0 {
		return ErrNoLink
	}
	return nil
}

// Withdraw makes a page private and ends all of its links, those of previews too.
func (s *Service) Withdraw(ctx context.Context, name string) error {
	s.following.Lock()
	defer s.following.Unlock()
	was, err := s.d.Q.PublishedState(ctx, name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ErrStorage
	}
	n, err := s.d.Q.WithdrawPage(ctx, name)
	if err != nil {
		return ErrStorage
	}
	s.settle(ctx, was.AskedItem)
	s.mu.Lock()
	s.previews = slices.DeleteFunc(s.previews, func(p preview) bool { return p.page.Name == name })
	s.mu.Unlock()
	if n == 0 {
		return ErrPrivate
	}
	return nil
}

// Preview makes a link for the owner's own browser, for an hour or until a restart. It keeps showing the version it was made
// for, which is the only one Publish takes once it was opened. Its server functions do not run: nobody accepted their rights yet.
func (s *Service) Preview(ctx context.Context, name string) (string, error) {
	origin := s.d.Origin(ctx)
	if origin == "" {
		return "", ErrNoAddress
	}
	page, err := s.d.Pages.Get(ctx, name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", ErrStorage
	}
	key, hash := newKey()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.previews) >= maxPreviews {
		s.previews = s.previews[1:]
	}
	s.previews = append(s.previews, preview{hash: hash, page: page, ends: s.d.Now().Add(previewLife)})
	return origin + "/" + previewRoot + "/" + key + "/", nil
}

// noteOpened notes that the preview of a page was opened.
func (s *Service) noteOpened(p publicpage.Page) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen[p.Name] = p.Version
}

// saw says whether version is the one of the page the owner opened last.
func (s *Service) saw(name, version string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen[name] == version
}

func (s *Service) previewed(key string) (publicpage.Page, bool) {
	hash := hashOf(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.previews {
		if p.hash == hash && s.d.Now().Before(p.ends) {
			return p.page, true
		}
	}
	return publicpage.Page{}, false
}

func pack(script string) ([]byte, error) {
	var b bytes.Buffer
	z, err := gzip.NewWriterLevel(&b, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	_, err = z.Write([]byte(script))
	err = errors.Join(err, z.Close())
	return b.Bytes(), err
}
