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
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrNotFound  = errors.New("there is no such page")
	ErrNoLink    = errors.New("there is no such link")
	ErrNoAddress = errors.New("set an address for published pages in Settings first")
	ErrChanged   = errors.New("the page changed meanwhile; look at it again before you publish it")
	ErrWarning   = errors.New("accept the warning first")
	ErrPrivate   = errors.New("publish the page first")
	ErrTaken     = errors.New("another link has this name")
	ErrInvalid   = errors.New("this link is not valid")
	ErrTooMany   = errors.New("this page has too many links; remove one first")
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
	Name  string   `json:"name"`
	Needs []string `json:"needs"`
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
	Name        string           `json:"name"`
	Title       string           `json:"title"`
	Description string           `json:"description,omitempty"`
	Version     string           `json:"version" doc:"The version in the workspace, which publishing names"`
	Built       int64            `json:"built"`
	Shared      []string         `json:"shared" doc:"Names of values that the visitors' half and the server's half both hold: every visitor can read them"`
	Functions   []SharedFunction `json:"functions" doc:"Server functions of the page. They do not answer visitors yet"`
	Published   int64            `json:"published,omitempty" doc:"When the version visitors get was published; missing while the page is private"`
	Changed     bool             `json:"changed" doc:"The workspace holds another version than visitors get"`
	Links       []SharedLink     `json:"links"`
}

type SharedPages struct {
	Address string       `json:"address,omitempty" doc:"Where published pages are; missing until the owner sets it"`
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

type Deps struct {
	Q     *db.Queries
	Store Store
	Pages Pages
	// Origin is the address of published pages, empty until the owner sets it.
	Origin func(ctx context.Context) string
	Now    func() time.Time
}

type preview struct {
	hash string
	page string
	ends time.Time
}

type Service struct {
	d        Deps
	mu       sync.Mutex
	previews []preview
}

func New(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{d: d}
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
			Name: r.Name, Title: r.Title, Description: r.Description, Version: r.Version, Built: r.BuiltAt, Shared: []string{}, Functions: []SharedFunction{},
			Published: r.PublishedAt, Changed: r.PublishedAt > 0 && r.PublishedVersion != r.Version, Links: append([]SharedLink{}, by[r.Name]...),
		}
		var fns []scripthost.FnSpec
		if errors.Join(json.Unmarshal([]byte(r.Functions), &fns), json.Unmarshal([]byte(r.Shared), &p.Shared)) != nil {
			return out, ErrStorage
		}
		for _, f := range fns {
			p.Functions = append(p.Functions, SharedFunction{Name: f.Name, Needs: append([]string{}, f.Needs...)})
		}
		out.Pages = append(out.Pages, p)
	}
	return out, nil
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

// Publish gives visitors the version the owner saw, and makes a link when one is asked for. Links from before stay.
func (s *Service) Publish(ctx context.Context, name, version string, understood bool, in *SharedLinkInput) (*SharedLink, error) {
	if !understood {
		return nil, ErrWarning
	}
	if s.d.Origin(ctx) == "" {
		return nil, ErrNoAddress
	}
	p, err := s.d.Pages.Get(ctx, name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, ErrStorage
	}
	if p.Version != version {
		return nil, ErrChanged
	}
	script, err := pack(p.Browser)
	if err != nil {
		return nil, ErrStorage
	}
	var link *SharedLink
	err = s.d.Store.Tx(ctx, func(q *db.Queries) error {
		now, err := q.GetPublicPage(ctx, name)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if now.Version != version {
			return ErrChanged
		}
		if err := q.PublishPage(ctx, db.PublishPageParams{Name: name, Version: version, Title: p.Title, Description: p.Description, Script: script, PublishedAt: s.d.Now().Unix()}); err != nil {
			return err
		}
		if in == nil {
			return nil
		}
		link, err = s.add(ctx, q, name, *in)
		return err
	})
	return link, stored(err)
}

// stored keeps errors with a meaning for the owner and hides those of the database.
func stored(err error) error {
	for _, known := range []error{nil, ErrNotFound, ErrNoLink, ErrChanged, ErrPrivate, ErrTaken, ErrInvalid, ErrTooMany} {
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
	n, err := s.d.Q.WithdrawPage(ctx, name)
	if err != nil {
		return ErrStorage
	}
	s.mu.Lock()
	s.previews = slices.DeleteFunc(s.previews, func(p preview) bool { return p.page == name })
	s.mu.Unlock()
	if n == 0 {
		return ErrPrivate
	}
	return nil
}

// Preview makes a link for the owner's own browser. It shows what the workspace holds, for an hour or until a restart.
func (s *Service) Preview(ctx context.Context, name string) (string, error) {
	origin := s.d.Origin(ctx)
	if origin == "" {
		return "", ErrNoAddress
	}
	if _, err := s.d.Pages.Get(ctx, name); errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	} else if err != nil {
		return "", ErrStorage
	}
	key, hash := newKey()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.previews) >= maxPreviews {
		s.previews = s.previews[1:]
	}
	s.previews = append(s.previews, preview{hash: hash, page: name, ends: s.d.Now().Add(previewLife)})
	return origin + "/" + previewRoot + "/" + key + "/", nil
}

func (s *Service) previewed(key string) string {
	hash := hashOf(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.previews {
		if p.hash == hash && s.d.Now().Before(p.ends) {
			return p.page
		}
	}
	return ""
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
