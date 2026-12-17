package deviceapi

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	FeatureServices       = "services"
	FeatureGoogleAccounts = "googleAccounts"
	EventServicesChanged  = "services.changed"

	PackageGoogleServices = "com.google.android.gms"
	PackagePlayStandIn    = "com.android.vending"
	PackageStore          = "app.popcan.store"

	maxServicesReply = 64 << 10
	maxServicesWord  = 128
	maxEmail         = 320
	MaxGoogle        = 64
)

// BundledPackages are the apps of the image that only services.configure can switch.
var BundledPackages = []string{PackageGoogleServices, PackagePlayStandIn, PackageStore}

type ServicesState struct {
	MicroG   bool              `json:"microg"`
	Store    bool              `json:"store"`
	Push     string            `json:"push"`
	Versions map[string]string `json:"versions"`
}

type ServicesConfigure struct {
	MicroG *bool `json:"microg,omitempty"`
	Store  *bool `json:"store,omitempty"`
}

type GoogleSignIn struct {
	Display   int    `json:"display"`
	Component string `json:"component"`
}

func (c *Client) services(ctx context.Context, method string, p any) (ServicesState, error) {
	if !c.Hello().Has(FeatureServices) {
		return ServicesState{}, &Error{Code: "unsupported"}
	}
	b, err := c.callRaw(ctx, method, p)
	if err != nil {
		return ServicesState{}, err
	}
	return DecodeServicesState(b)
}

func (c *Client) ServicesState(ctx context.Context) (ServicesState, error) {
	return c.services(ctx, "services.state", nil)
}

func (c *Client) ConfigureServices(ctx context.Context, p ServicesConfigure) (ServicesState, error) {
	if p.MicroG == nil && p.Store == nil {
		return ServicesState{}, ErrInvalid
	}
	return c.services(ctx, "services.configure", p)
}

func (c *Client) google(ctx context.Context, method string, p any) ([]byte, error) {
	if !c.Hello().Has(FeatureGoogleAccounts) {
		return nil, &Error{Code: "unsupported"}
	}
	return c.callRaw(ctx, method, p)
}

func (c *Client) GoogleAccounts(ctx context.Context) ([]string, error) {
	b, err := c.google(ctx, "accounts.google.list", nil)
	if err != nil {
		return nil, err
	}
	return DecodeGoogleAccounts(b)
}

// AddGoogleAccount opens microG's own sign-in on the display. It knows nothing of what is typed there.
func (c *Client) AddGoogleAccount(ctx context.Context, display int) (GoogleSignIn, error) {
	if display <= 0 || display > MaxDisplayID {
		return GoogleSignIn{}, ErrInvalid
	}
	b, err := c.google(ctx, "accounts.google.add", map[string]int{"display": display})
	if err != nil {
		return GoogleSignIn{}, err
	}
	var out GoogleSignIn
	if len(b) > maxServicesReply || json.Unmarshal(b, &out) != nil || out.Display != display {
		return GoogleSignIn{}, ErrProtocol
	}
	return out, nil
}

func (c *Client) RemoveGoogleAccount(ctx context.Context, email string) ([]string, error) {
	if !ValidEmail(email) {
		return nil, ErrInvalid
	}
	b, err := c.google(ctx, "accounts.google.remove", map[string]string{"email": email})
	if err != nil {
		return nil, err
	}
	return DecodeGoogleAccounts(b)
}

// ValidEmail is loose about addresses and strict about what could change how a line reads.
func ValidEmail(s string) bool {
	at := strings.LastIndexByte(s, '@')
	return at > 0 && at < len(s)-1 && len(s) <= maxEmail && utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return r == ' ' || r == '<' || r == '>' || !unicode.IsPrint(r)
	})
}

func DecodeServicesState(b []byte) (ServicesState, error) {
	var in struct {
		MicroG   *bool             `json:"microg"`
		Store    *bool             `json:"store"`
		Push     string            `json:"push"`
		Versions map[string]string `json:"versions"`
	}
	if len(b) > maxServicesReply || json.Unmarshal(b, &in) != nil || in.MicroG == nil || in.Store == nil {
		return ServicesState{}, ErrProtocol
	}
	out := ServicesState{MicroG: *in.MicroG, Store: *in.Store, Versions: map[string]string{}}
	if word(in.Push) {
		out.Push = in.Push
	}
	for _, p := range BundledPackages {
		if v := in.Versions[p]; word(v) {
			out.Versions[p] = v
		}
	}
	return out, nil
}

func word(s string) bool {
	return s != "" && len(s) <= maxServicesWord && !strings.ContainsFunc(s, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && !strings.ContainsRune("._-+ ()", r)
	})
}

func DecodeGoogleAccounts(b []byte) ([]string, error) {
	var in struct {
		Accounts []struct {
			Email string `json:"email"`
		} `json:"accounts"`
	}
	if len(b) > maxServicesReply || json.Unmarshal(b, &in) != nil {
		return nil, ErrProtocol
	}
	out := []string{}
	for _, a := range in.Accounts {
		if len(out) == MaxGoogle {
			break
		}
		if ValidEmail(a.Email) && !slices.Contains(out, a.Email) {
			out = append(out, a.Email)
		}
	}
	slices.Sort(out)
	return out, nil
}
