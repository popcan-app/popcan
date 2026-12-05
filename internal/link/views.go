package link

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/id"

	"github.com/popcan-app/popcan/internal/store/db"
)

const fallbackLocale = "en"

func pick[T any](m map[string]T, locale string) T {
	if v, ok := m[locale]; ok {
		return v
	}
	return m[fallbackLocale]
}

func field[T any](m map[string]T, locale, last string, get func(T) string) string {
	if v, ok := m[locale]; ok {
		if s := get(v); s != "" {
			return s
		}
	}
	if v, ok := m[fallbackLocale]; ok {
		if s := get(v); s != "" {
			return s
		}
	}
	return last
}

type LinkNewsItem struct {
	ID        string `json:"id"`
	Severity  string `json:"severity" enum:"info,warning,critical"`
	Tag       string `json:"tag,omitempty" enum:"release,image,tip,product"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	PublishAt int64  `json:"publishAt"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
	Pinned    bool   `json:"pinned"`
	Read      bool   `json:"read"`
	Image     string `json:"image,omitempty"`
}

type LinkBanner struct {
	Severity string `json:"severity" enum:"info,warning,critical"`
	Text     string `json:"text"`
	URL      string `json:"url,omitempty"`
}

type LinkNews struct {
	Off    bool           `json:"off"`
	Total  int            `json:"total"`
	Items  []LinkNewsItem `json:"items"`
	Unread int            `json:"unread"`
	Banner *LinkBanner    `json:"banner,omitempty"`
}

func visible(n bundle.News, now time.Time) bool {
	if n.PublishAt.After(now) || (!n.ExpiresAt.IsZero() && !n.ExpiresAt.After(now)) {
		return false
	}
	return len(n.Audience.Channels) == 0 || slices.Contains(n.Audience.Channels, Channel)
}

const (
	FilterAll      = "all"
	FilterUnread   = "unread"
	FilterInfo     = bundle.SeverityInfo
	FilterWarning  = bundle.SeverityWarning
	FilterCritical = bundle.SeverityCritical
	FilterRelease  = bundle.TagRelease
	FilterImage    = bundle.TagImage
	FilterTip      = bundle.TagTip
	FilterProduct  = bundle.TagProduct
)

func keep(filter string, it LinkNewsItem) bool {
	switch filter {
	case "", FilterAll:
		return true
	case FilterUnread:
		return !it.Read
	case FilterRelease, FilterImage, FilterTip, FilterProduct:
		return it.Tag == filter
	}
	return it.Severity == filter
}

func (s *Service) News(ctx context.Context, locale, filter string) LinkNews {
	out := LinkNews{Items: []LinkNewsItem{}}
	if !s.opt.Switches(ctx).news() {
		out.Off = true
		return out
	}
	b, _ := s.current(ctx)
	if b == nil {
		return out
	}
	read := map[string]bool{}
	if ids, err := s.opt.Q.LinkNewsReadList(ctx); err == nil {
		for _, v := range ids {
			read[v] = true
		}
	}
	now := s.opt.Now()
	for _, n := range b.News {
		if !visible(n, now) {
			continue
		}
		txt := pick(n.Texts, locale)
		it := LinkNewsItem{ID: n.ID, Severity: n.Severity, Tag: n.Tag, Title: txt.Title, Body: txt.Body, PublishAt: n.PublishAt.Unix(), Pinned: n.Pinned, Read: read[n.ID]}
		if !n.ExpiresAt.IsZero() {
			it.ExpiresAt = n.ExpiresAt.Unix()
		}
		if n.Image != nil {
			it.Image = AssetPath(n.Image.SHA256)
		}
		out.Items = append(out.Items, it)
	}
	slices.SortFunc(out.Items, func(a, b LinkNewsItem) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(b.PublishAt, a.PublishAt), cmp.Compare(a.ID, b.ID))
	})
	if len(out.Items) > MaxNews {
		out.Items = out.Items[:MaxNews]
	}
	out.Total = len(out.Items)
	kept := out.Items[:0]
	for _, it := range out.Items {
		if !it.Read {
			out.Unread++
		}
		if keep(filter, it) {
			kept = append(kept, it)
		}
	}
	out.Items = kept
	if bn := b.Banner; bn != nil && (bn.Until.IsZero() || bn.Until.After(now)) {
		out.Banner = &LinkBanner{Severity: bn.Severity, Text: pick(bn.Texts, locale).Text, URL: bn.URL}
	}
	return out
}

func (s *Service) MarkRead(ctx context.Context, newsID string) error {
	if !s.opt.Switches(ctx).news() {
		return ErrOff
	}
	b, _ := s.current(ctx)
	if b == nil || !slices.ContainsFunc(b.News, func(n bundle.News) bool { return n.ID == newsID }) {
		return ErrNotFound
	}
	now := s.opt.Now()
	if err := s.opt.Q.LinkNewsRead(ctx, db.LinkNewsReadParams{ID: newsID, ReadAt: now.Unix()}); err != nil {
		return err
	}
	return s.opt.Q.LinkNewsReadPrune(ctx, now.AddDate(-1, 0, 0).Unix())
}

type LinkAchievement struct {
	Slug        string        `json:"slug"`
	Category    string        `json:"category"`
	Series      string        `json:"series,omitempty"`
	Tier        string        `json:"tier" enum:"bronze,silver,gold,platinum"`
	Points      int           `json:"points"`
	Hidden      bool          `json:"hidden"`
	Secret      bool          `json:"secret"`
	Title       string        `json:"title"`
	Description string        `json:"description"`
	TabIcon     string        `json:"tabIcon"`
	Colors      LinkCanColors `json:"colors"`
	Preview     string        `json:"preview,omitempty"`
	Current     int64         `json:"current"`
	Target      int64         `json:"target"`
	Unit        string        `json:"unit,omitempty"`
	Unlocked    bool          `json:"unlocked"`
	UnlockedAt  string        `json:"unlockedAt,omitempty"`
	Source      string        `json:"source,omitempty"`
	RarityBP    int           `json:"rarityBp"`
	RarityNew   bool          `json:"rarityNew"`
}

type LinkCanColors struct {
	Base   string `json:"base"`
	Ink    string `json:"ink"`
	Tab    string `json:"tab"`
	Accent string `json:"accent"`
}

func preview(a bundle.Achievement) *bundle.Asset {
	if a.Preview != nil {
		return a.Preview
	}
	for _, v := range a.Variants {
		if v.Default && v.Preview != nil {
			return v.Preview
		}
	}
	return nil
}

type LinkAchievements struct {
	Off       bool              `json:"off"`
	Identity  bool              `json:"identity"`
	ShortID   string            `json:"shortId,omitempty"`
	Items     []LinkAchievement `json:"items"`
	Points    int               `json:"points"`
	MaxPoints int               `json:"maxPoints"`
	Unlocked  int               `json:"unlocked"`
	Instances int               `json:"instances"`
}

type tierDef struct {
	name   string
	points int
}

var tiers = []tierDef{{"bronze", 10}, {"silver", 25}, {"gold", 50}, {"platinum", 100}}

func tier(n int) (string, int) {
	i := min(max(n, 1), len(tiers)) - 1
	return tiers[i].name, tiers[i].points
}

func (s *Service) Achievements(ctx context.Context, locale string) LinkAchievements {
	out := LinkAchievements{Items: []LinkAchievement{}}
	if !s.opt.Switches(ctx).achievements() {
		out.Off = true
		return out
	}
	b, st := s.current(ctx)
	if st != nil {
		out.Identity = true
		out.ShortID = id.Short(st.ID)
		out.Instances = st.Instances
	}
	if b == nil {
		return out
	}
	unlocks := map[string]bundle.Unlock{}
	progress := map[string]bundle.Progress{}
	rarity := map[string]bundle.Rarity{}
	if st != nil {
		for _, u := range st.Unlocks {
			unlocks[u.Slug] = u
		}
		for _, p := range st.Progress {
			progress[p.Slug] = p
		}
		for _, r := range st.Rarity {
			rarity[r.Slug] = r
		}
	}
	for _, a := range b.Catalog {
		u, unlocked := unlocks[a.Slug]
		if a.Retired && !unlocked {
			continue
		}
		name, points := tier(a.Tier)
		it := LinkAchievement{
			Slug: a.Slug, Category: a.Category, Series: a.Series, Tier: name, Points: points, TabIcon: a.TabIcon, Target: a.Rule.Target, Unit: a.Rule.Unit, Unlocked: unlocked, Secret: a.Hidden,
			Colors: LinkCanColors{Base: a.Colors.Base, Ink: a.Colors.Ink, Tab: a.Colors.Tab, Accent: a.Colors.Accent},
		}
		if a.Hidden && !unlocked {
			it.Hidden = true
		} else {
			txt := pick(a.Texts, locale)
			it.Title, it.Description = txt.Title, txt.Description
			if p := preview(a); p != nil {
				it.Preview = AssetPath(p.SHA256)
			}
		}
		if p, ok := progress[a.Slug]; ok {
			it.Current = p.Current
			if p.Target > 0 {
				it.Target = p.Target
			}
		}
		if unlocked {
			it.UnlockedAt, it.Source = u.At, u.Source
			it.Current = max(it.Current, it.Target)
			out.Unlocked++
			out.Points += points
		}
		if r, ok := rarity[a.Slug]; ok {
			it.RarityBP, it.RarityNew = r.BasisPoints, r.New
		}
		out.MaxPoints += points
		out.Items = append(out.Items, it)
	}
	slices.SortFunc(out.Items, func(a, b LinkAchievement) int {
		return cmp.Or(cmp.Compare(a.Category, b.Category), cmp.Compare(a.Series, b.Series), cmp.Compare(tierRank(a.Tier), tierRank(b.Tier)), cmp.Compare(a.Slug, b.Slug))
	})
	return out
}

func tierRank(name string) int {
	return slices.IndexFunc(tiers, func(t tierDef) bool { return t.name == name })
}

type LinkSupportRegion struct {
	Region   string  `json:"region"`
	Currency string  `json:"currency"`
	OneTime  []int64 `json:"oneTime"`
	Monthly  []int64 `json:"monthly"`
}

type LinkSupport struct {
	Off          bool                `json:"off"`
	SiteURL      string              `json:"siteUrl,omitempty"`
	Regions      []LinkSupportRegion `json:"regions"`
	OneTimeAt    string              `json:"oneTimeAt,omitempty"`
	Subscription string              `json:"subscription,omitempty" enum:"active,inactive"`
	Months       int                 `json:"months"`
}

func (s *Service) Support(ctx context.Context) LinkSupport {
	out := LinkSupport{Regions: []LinkSupportRegion{}}
	if !s.opt.Switches(ctx).Enabled {
		out.Off = true
		return out
	}
	b, st := s.current(ctx)
	if b != nil {
		out.SiteURL = b.Support.SiteURL
		for _, r := range b.Support.Regions {
			out.Regions = append(out.Regions, LinkSupportRegion{Region: r.Region, Currency: r.Currency, OneTime: slices.Clone(r.OneTime), Monthly: slices.Clone(r.Monthly)})
		}
		slices.SortFunc(out.Regions, func(a, b LinkSupportRegion) int {
			return cmp.Or(cmp.Compare(a.Region, b.Region), cmp.Compare(a.Currency, b.Currency))
		})
	}
	if st != nil {
		out.OneTimeAt, out.Subscription, out.Months = st.Support.OneTimeAt, st.Support.Subscription, st.Support.Months
	}
	return out
}
