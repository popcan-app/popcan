package link

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/contractstest"
	"github.com/popcan-app/contracts/paytoken"

	"github.com/popcan-app/popcan/internal/link/assets"
)

var pngHeader = []byte("\x89PNG\r\n\x1a\n")

func img(t *testing.T, seed string) (bundle.Asset, []byte) {
	t.Helper()
	raw := append(bytes.Clone(pngHeader), seed...)
	sum := sha256.Sum256(raw)
	sha := hex.EncodeToString(sum[:])
	return bundle.Asset{SHA256: sha, Size: int64(len(raw)), URL: "https://assets.example.test/" + sha + ".png"}, raw
}

type richRig struct {
	rig
	news, preview, variant, logo, texture bundle.Asset
}

func setupRich(t *testing.T) richRig {
	t.Helper()
	r := setup(t, true)
	cache, err := assets.Open(assets.Options{Dir: t.TempDir(), Cap: 1 << 20, Now: contractstest.Epoch})
	if err != nil {
		t.Fatal(err)
	}
	r.svc.opt.Assets = cache
	rr := richRig{rig: r}
	var newsRaw, previewRaw, variantRaw, logoRaw, textureRaw []byte
	rr.news, newsRaw = img(t, "news")
	rr.preview, previewRaw = img(t, "preview")
	rr.variant, variantRaw = img(t, "variant")
	rr.logo, logoRaw = img(t, "logo")
	rr.texture, textureRaw = img(t, "texture")
	r.fetch.assets = map[string][]byte{rr.news.SHA256: newsRaw, rr.preview.SHA256: previewRaw, rr.variant.SHA256: variantRaw, rr.logo.SHA256: logoRaw, rr.texture.SHA256: textureRaw}

	b := sampleBundle(3)
	b.News[1].Image = &rr.news
	b.News[1].Tag = bundle.TagRelease
	b.News[2].Tag = bundle.TagTip
	b.Catalog[0].Preview = &rr.preview
	b.Catalog[0].CanTexture = rr.texture
	b.Catalog[1].Variants = []bundle.Variant{{Name: "v", CanTexture: rr.texture, Preview: &rr.variant, Crop: bundle.Rect{W: 10, H: 10}, Default: true}}
	b.Catalog[2].Preview = &rr.preview
	b.Providers = []bundle.Provider{
		{
			Slug: "zeta-cloud", Region: "eu", Sort: 20, Logo: &rr.logo, Badges: []string{"popular"}, PromoCode: "POPCAN",
			Texts: map[string]bundle.ProviderText{
				"en":    {Name: "Zeta Cloud", Description: "Zeta", PromoTitle: "First month free", PromoText: "Use the code at checkout.\nNew accounts only."},
				"pt-BR": {Name: "Zeta Nuvem", Description: "Zeta BR"},
			},
			Plans: []bundle.Plan{
				{ID: "z8", CPU: 8, RAMMB: 16384, DiskGB: 320, DiskKind: "nvme", TrafficTB: 20, Location: "Example City", PriceMinor: 1990, Currency: "EUR", Period: "month", Sort: 2},
				{ID: "z4", CPU: 4, RAMMB: 8192, DiskGB: 160, DiskKind: "nvme", TrafficTB: 20, Location: "Other Town", PriceMinor: 990, Currency: "EUR", Period: "month", Sort: 1, Texts: map[string]bundle.PlanText{"en": {Name: "Starter"}, "pt-BR": {Name: "Inicial"}}},
			},
		},
		{
			Slug: "alpha-host", Region: "eu", Sort: 30,
			Texts: map[string]bundle.ProviderText{"en": {Description: "Alpha"}},
			Plans: []bundle.Plan{{ID: "a2", CPU: 4, RAMMB: 8192, DiskGB: 40, DiskKind: "ssd", TrafficTB: 1, Location: "Example City", PriceMinor: 499, Currency: "EUR", Period: "month", Sort: 1}},
		},
	}
	r.fetch.bundle = seal(t, b)
	r.fetch.state = r.state(t, 1)
	if err := r.svc.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	return rr
}

func TestNewsFilterAndImage(t *testing.T) {
	r := setupRich(t)
	ctx := t.Context()
	if err := r.svc.MarkRead(ctx, "old"); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		filter string
		want   []string
	}{
		{FilterAll, []string{"pin", "new", "old"}},
		{"", []string{"pin", "new", "old"}},
		{FilterUnread, []string{"pin", "new"}},
		{FilterWarning, []string{"new"}},
		{FilterCritical, nil},
		{FilterRelease, []string{"new"}},
		{FilterTip, []string{"pin"}},
		{FilterImage, nil},
		{FilterProduct, nil},
		{"bogus", nil},
	}
	for _, tc := range tests {
		n := r.svc.News(ctx, "en", tc.filter)
		var got []string
		for _, it := range n.Items {
			got = append(got, it.ID)
		}
		if !equal(got, tc.want) || n.Unread != 2 || n.Total != 3 {
			t.Errorf("filter %q: %v unread %d total %d", tc.filter, got, n.Unread, n.Total)
		}
	}
	n := r.svc.News(ctx, "en", FilterWarning)
	if n.Items[0].Image != "/api/v1/link/assets/"+r.news.SHA256 || n.Items[0].Tag != bundle.TagRelease {
		t.Fatalf("image %q tag %q", n.Items[0].Image, n.Items[0].Tag)
	}
	if all := r.svc.News(ctx, "en", FilterAll); all.Items[2].ID != "old" || all.Items[2].Tag != "" {
		t.Fatalf("untagged %+v", all.Items[2])
	}
	*r.sw = Switches{Enabled: true, Achievements: true}
	if err := r.svc.MarkRead(ctx, "new"); !errors.Is(err, ErrOff) {
		t.Fatalf("mark read while news off: %v", err)
	}
}

func TestAchievementPreviewsAndSecrets(t *testing.T) {
	r := setupRich(t)
	a := r.svc.Achievements(t.Context(), "en")
	by := map[string]LinkAchievement{}
	for _, it := range a.Items {
		by[it.Slug] = it
	}
	if got := by["devices.first"].Preview; got != AssetPath(r.preview.SHA256) {
		t.Fatalf("preview %q", got)
	}
	if got := by["devices.fleet"].Preview; got != AssetPath(r.variant.SHA256) {
		t.Fatalf("variant preview %q", got)
	}
	if s := by["agents.secret"]; !s.Secret || s.Hidden || s.Preview == "" {
		t.Fatalf("unlocked secret %+v", s)
	}
	if by["devices.first"].Colors.Base != "#ffffff" {
		t.Fatalf("colors %+v", by["devices.first"].Colors)
	}

	r.svc.opt.Identity = nil
	r.svc.state = nil
	locked := map[string]LinkAchievement{}
	for _, it := range r.svc.Achievements(t.Context(), "en").Items {
		locked[it.Slug] = it
	}
	if s := locked["agents.secret"]; !s.Secret || !s.Hidden || s.Title != "" || s.Preview != "" {
		t.Fatalf("locked secret leaks: %+v", s)
	}
}

func TestHosting(t *testing.T) {
	r := setupRich(t)
	ctx := t.Context()
	h := r.svc.Hosting(ctx, "en", "")
	if h.Off || h.Sort != SortPopular || h.Plans != 3 || len(h.Providers) != 2 {
		t.Fatalf("hosting %+v", h)
	}
	z := h.Providers[0]
	if z.Slug != "zeta-cloud" || z.Plans[0].ID != "z4" || z.Logo != AssetPath(r.logo.SHA256) || z.PromoCode != "POPCAN" {
		t.Fatalf("popular order %+v", z)
	}
	if z.Plans[0].Href != "https://portal.example.test/r/zeta-cloud/z4" || z.Href != z.Plans[0].Href {
		t.Fatalf("href %q %q", z.Href, z.Plans[0].Href)
	}
	if !equal(z.Locations, []string{"Example City", "Other Town"}) {
		t.Fatalf("locations %v", z.Locations)
	}
	if z.Name != "Zeta Cloud" || z.PromoTitle != "First month free" || z.PromoText != "Use the code at checkout.\nNew accounts only." || z.Plans[0].Name != "Starter" || z.Plans[1].Name != "z8" {
		t.Fatalf("texts %+v", z)
	}
	if a := h.Providers[1]; a.Name != "alpha-host" || a.PromoTitle != "" || a.PromoText != "" || a.Plans[0].Name != "a2" {
		t.Fatalf("fallback to slug and id %+v", a)
	}
	for _, tc := range []struct{ locale, name, desc, plan string }{
		{"pt-BR", "Zeta Nuvem", "Zeta BR", "Inicial"},
		{"de", "Zeta Cloud", "Zeta", "Starter"},
		{"", "Zeta Cloud", "Zeta", "Starter"},
	} {
		z := r.svc.Hosting(ctx, tc.locale, "").Providers[0]
		if z.Name != tc.name || z.Description != tc.desc || z.Plans[0].Name != tc.plan || z.PromoTitle != "First month free" {
			t.Errorf("locale %q: %+v", tc.locale, z)
		}
	}
	if p := r.svc.Hosting(ctx, "en", SortPrice); p.Providers[0].Slug != "alpha-host" || p.Sort != SortPrice {
		t.Fatalf("price order %+v", p.Providers[0])
	}
	r.sw.Portal = "https://portal.example.test/evil?x=1"
	if p := r.svc.Hosting(ctx, "en", ""); p.Providers[0].Href != "" || p.Providers[0].Plans[0].Href != "" {
		t.Fatal("href built from an invalid portal origin")
	}
	r.sw.Hosting = false
	if p := r.svc.Hosting(ctx, "en", ""); !p.Off || len(p.Providers) != 0 {
		t.Fatalf("hosting off %+v", p)
	}
}

func TestReferralRefusesNonSlugs(t *testing.T) {
	for _, plan := range []string{"../x", "a/b", "a?b", "A", ""} {
		if got := referral("https://portal.example.test", "zeta", plan); got != "" {
			t.Errorf("plan %q gave %q", plan, got)
		}
	}
}

func TestAssets(t *testing.T) {
	r := setupRich(t)
	ctx := t.Context()
	raw, ct, err := r.svc.Asset(ctx, r.preview.SHA256)
	if err != nil || ct != "image/png" || !bytes.HasPrefix(raw, pngHeader) {
		t.Fatalf("preview: %v %q", err, ct)
	}
	calls := r.fetch.assetCalls
	if _, _, err := r.svc.Asset(ctx, r.preview.SHA256); err != nil || r.fetch.assetCalls != calls {
		t.Fatalf("cached asset fetched again: %v %d", err, r.fetch.assetCalls)
	}

	tests := []struct {
		name string
		sha  string
		sw   Switches
		want error
	}{
		{"full texture is never served", r.texture.SHA256, *r.sw, ErrNotFound},
		{"unreferenced", strings.Repeat("ab", 32), *r.sw, ErrNotFound},
		{"not a hash", "../../etc/passwd", *r.sw, ErrNotFound},
		{"upper case hash", strings.ToUpper(r.logo.SHA256), *r.sw, ErrNotFound},
		{"logo while hosting off", r.logo.SHA256, Switches{Enabled: true, News: true, Achievements: true}, ErrNotFound},
		{"news image while news off", r.news.SHA256, Switches{Enabled: true, Achievements: true, Hosting: true}, ErrNotFound},
		{"master off", r.news.SHA256, Switches{News: true, Achievements: true, Hosting: true}, ErrOff},
	}
	saved := *r.sw
	for _, tc := range tests {
		*r.sw = tc.sw
		before := r.fetch.assetCalls
		if _, _, err := r.svc.Asset(ctx, tc.sha); !errors.Is(err, tc.want) || r.fetch.assetCalls != before {
			t.Errorf("%s: %v, %d fetches", tc.name, err, r.fetch.assetCalls-before)
		}
	}
	*r.sw = saved

	r.fetch.assets[r.logo.SHA256] = []byte("<svg onload=alert(1)>")
	if _, _, err := r.svc.Asset(ctx, r.logo.SHA256); !errors.Is(err, ErrDocument) {
		t.Fatalf("non-image served: %v", err)
	}
	if n, _ := r.svc.opt.Assets.Usage(); n != 1 {
		t.Fatalf("cache holds %d items", n)
	}

	r.fetch.err = errors.New("down")
	before := r.fetch.assetCalls
	for range 3 {
		if _, _, err := r.svc.Asset(ctx, r.news.SHA256); !errors.Is(err, ErrFetch) {
			t.Fatalf("down: %v", err)
		}
	}
	if r.fetch.assetCalls-before != 1 {
		t.Fatalf("failed asset retried %d times inside the cooldown", r.fetch.assetCalls-before)
	}
}

func TestAssetsRetainedByBundle(t *testing.T) {
	r := setupRich(t)
	ctx := t.Context()
	for _, sha := range []string{r.preview.SHA256, r.logo.SHA256} {
		if _, _, err := r.svc.Asset(ctx, sha); err != nil {
			t.Fatal(err)
		}
	}
	b := sampleBundle(4)
	b.Catalog[0].Preview = &r.preview
	r.fetch.bundle = seal(t, b)
	if err := r.svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if r.fetch.since != 3 {
		t.Fatalf("since %d", r.fetch.since)
	}
	if n, _ := r.svc.opt.Assets.Usage(); n != 1 {
		t.Fatalf("unreferenced assets kept: %d", n)
	}
}

func TestPayLink(t *testing.T) {
	r := setupRich(t)
	ctx := t.Context()
	l, err := r.svc.PayLink(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(l.URL)
	if err != nil || u.RawQuery != "" || !strings.HasPrefix(u.Fragment, "t=") {
		t.Fatalf("url %q", l.URL)
	}
	tok, err := paytoken.Verify(strings.TrimPrefix(u.Fragment, "t="), u.Hostname(), contractstest.Epoch(), paytoken.MaxTTL)
	if err != nil || tok.ID != r.me.ID() || !tok.Has(paytoken.ScopeCheckout) || tok.Has(paytoken.ScopeCancel) {
		t.Fatalf("token %+v: %v", tok, err)
	}
	if l.ExpiresAt != contractstest.Epoch().Add(10*time.Minute).Unix() {
		t.Fatalf("expires %d", l.ExpiresAt)
	}
	l2, err := r.svc.PayLink(ctx, []string{paytoken.ScopeHistory, paytoken.ScopeCancel})
	if err != nil || l2.URL == l.URL || !equal(l2.Scope, []string{"cancel", "history"}) {
		t.Fatalf("second link: %v %+v", err, l2)
	}
	tests := []struct {
		name  string
		scope []string
		edit  func()
		want  error
	}{
		{"unknown scope", []string{"admin"}, nil, ErrInput},
		{"repeated scope", []string{"history", "history"}, nil, ErrInput},
		{"no identity", nil, func() { r.svc.opt.Identity = fakeIdentity{} }, ErrNoIdentity},
		{"master off", nil, func() { r.sw.Enabled = false }, ErrOff},
	}
	for _, tc := range tests {
		if tc.edit != nil {
			tc.edit()
		}
		if _, err := r.svc.PayLink(ctx, tc.scope); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

func TestNextDelay(t *testing.T) {
	every := 6 * time.Hour
	tests := []struct {
		name  string
		err   error
		fails int
		want  time.Duration
	}{
		{"ok", nil, 0, every},
		{"off", ErrOff, 0, every},
		{"unpinned", ErrUnpinned, 0, every},
		{"first failure", ErrFetch, 1, 5 * time.Minute},
		{"third failure", ErrFetch, 3, 20 * time.Minute},
		{"failures never exceed the period", ErrFetch, 30, every},
		{"busy honours retryAfter", &Busy{After: 2 * time.Hour}, 1, 2 * time.Hour},
		{"busy short retryAfter still backs off", &Busy{After: time.Second}, 3, 20 * time.Minute},
		{"busy capped at a day", &Busy{After: 7 * 24 * time.Hour}, 1, 24 * time.Hour},
	}
	for _, tc := range tests {
		if got := NextDelay(every, tc.err, tc.fails); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestBusyGatesEveryCall(t *testing.T) {
	r := setupRich(t)
	ctx := t.Context()
	r.fetch.err = &Busy{After: time.Hour}
	var busy *Busy
	if err := r.svc.Refresh(ctx); !errors.As(err, &busy) || busy.After != time.Hour {
		t.Fatalf("refresh: %v", err)
	}
	r.fetch.err = errors.New("must not be called")
	r.fetch.bundle = nil
	calls := r.fetch.stateCalls
	if err := r.svc.Refresh(ctx); !errors.As(err, &busy) || r.fetch.stateCalls != calls {
		t.Fatalf("refresh inside the window: %v", err)
	}
	if _, err := r.svc.RequestExport(ctx); !errors.As(err, &busy) {
		t.Fatalf("export inside the window: %v", err)
	}
	if s := r.svc.Status(ctx); s.LastError != "busy" || s.RetryAt != contractstest.Epoch().Add(time.Hour).Unix() {
		t.Fatalf("status %+v", s)
	}
}

func TestHostingPromoFallsBackAsOne(t *testing.T) {
	p := bundle.Provider{Slug: "zeta", Texts: map[string]bundle.ProviderText{
		"en":    {PromoTitle: "First month free", PromoText: "Use the code at checkout."},
		"pt-BR": {PromoTitle: "Primeiro mês grátis"},
		"de":    {PromoText: "Nur für neue Konten."},
		"fr":    {Name: "Zeta FR"},
	}}
	for _, tc := range []struct{ locale, title, text string }{
		{"en", "First month free", "Use the code at checkout."},
		{"pt-BR", "Primeiro mês grátis", ""},
		{"de", "", "Nur für neue Konten."},
		{"fr", "First month free", "Use the code at checkout."},
		{"es", "First month free", "Use the code at checkout."},
	} {
		got := rankProvider(p, tc.locale, "", "").p
		if got.PromoTitle != tc.title || got.PromoText != tc.text {
			t.Errorf("locale %q: %q / %q", tc.locale, got.PromoTitle, got.PromoText)
		}
	}
}
