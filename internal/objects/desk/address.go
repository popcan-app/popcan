package desk

import (
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/objects"
)

const other = "other"

var providers = []objects.StorageProvider{
	{ID: "amazon", Name: "Amazon S3", Needs: "region", Form: "https://s3.{region}.amazonaws.com", Keys: "https://console.aws.amazon.com/iam/home#/security_credentials", Prices: "https://aws.amazon.com/s3/pricing/"},
	{ID: "cloudflare", Name: "Cloudflare R2", Needs: "account", Form: "https://{account}.r2.cloudflarestorage.com", Keys: "https://dash.cloudflare.com/?to=/:account/r2/api-tokens", Prices: "https://developers.cloudflare.com/r2/pricing/"},
	{ID: "backblaze", Name: "Backblaze B2", Needs: "region", Form: "https://s3.{region}.backblazeb2.com", Keys: "https://secure.backblaze.com/app_keys.htm", Prices: "https://www.backblaze.com/cloud-storage/pricing"},
	{ID: "hetzner", Name: "Hetzner", Needs: "region", Form: "https://{region}.your-objectstorage.com", Keys: "https://console.hetzner.com/", Prices: "https://www.hetzner.com/storage/object-storage/"},
	{ID: "wasabi", Name: "Wasabi", Needs: "region", Form: "https://s3.{region}.wasabisys.com", Keys: "https://console.wasabisys.com/", Prices: "https://wasabi.com/pricing"},
	{ID: other, Name: "Another provider", Needs: "address"},
}

var (
	wordForm = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	keyForm  = regexp.MustCompile(`^[!-~]{1,200}$`)
)

// outside is the storage the owner typed, with its address in one form. The secret is not looked at.
func (d *Desk) outside(in objects.StorageAsk) (objects.Storage, error) {
	in.Provider = strings.TrimSpace(in.Provider)
	if in.Provider == "" {
		in.Provider = other
	}
	i := slices.IndexFunc(providers, func(p objects.StorageProvider) bool { return p.ID == in.Provider })
	if i < 0 {
		return objects.Storage{}, objects.ErrInvalid
	}
	p, at, region := providers[i], in.Address, strings.TrimSpace(in.Region)
	switch p.Needs {
	case "region":
		if region = strings.ToLower(region); !wordForm.MatchString(region) {
			return objects.Storage{}, objects.ErrInvalid
		}
		at = strings.ReplaceAll(p.Form, "{region}", region)
	case "account":
		account := strings.ToLower(strings.TrimSpace(in.Account))
		if !wordForm.MatchString(account) {
			return objects.Storage{}, objects.ErrInvalid
		}
		at, region = strings.ReplaceAll(p.Form, "{account}", account), "auto"
	}
	at, region, err := places.S3Address(at, region)
	if err != nil {
		return objects.Storage{}, objects.ErrInvalid
	}
	u, err := url.Parse(at)
	if err != nil {
		return objects.Storage{}, objects.ErrInvalid
	}
	h := u.Hostname()
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		h = "127.0.0.1"
	}
	if a, err := netip.ParseAddr(h); err == nil && !d.o.Allow(a) {
		return objects.Storage{}, objects.ErrInvalid
	}
	s := objects.Storage{
		Kind: objects.Outside, Provider: p.ID, Address: at, Region: region, AccessKey: strings.TrimSpace(in.Key), Only: strings.TrimSpace(in.Bucket),
		Secret: objects.NewSecret(strings.TrimSpace(in.Secret)),
	}
	if !keyForm.MatchString(s.AccessKey) || s.Only != "" && !outsideForm.MatchString(s.Only) {
		return objects.Storage{}, objects.ErrInvalid
	}
	return s, nil
}

// outsideForm is wider than the form of our own names, since the bucket is there already.
var outsideForm = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

// Prices is the page of a provider that says what it costs, empty when nobody knows it.
func Prices(provider string) string {
	for _, p := range providers {
		if p.ID == provider {
			return p.Prices
		}
	}
	return ""
}
