package deviceapi

import (
	"context"
	"slices"
)

const (
	FeatureAppPermissions = "appPermissions"
	FeatureAppEnabled     = "appEnabled"
	FeatureAppSizes       = "appSizes"
	FeatureAppAccess      = "appAccess"
	FeatureLinkSelection  = "linkSelection"
	// FeatureAppUsers: the calls about one app take the user of a copy, and the permission policy keeps choices per user.
	FeatureAppUsers   = "appUsers"
	PermissionDefault = "default"
	maxDomains        = 64
)

var (
	PermissionGroups = []string{"contacts", "phone", "sms", "calendar", "camera", "mic", "location", "files", "notifications", "nearby", "activity", "sensors"}
	PermissionLevels = []string{"allow", "use", "ask", "deny"}
	BatteryModes     = []string{"unrestricted", "optimized", "restricted"}
	Origins          = []string{"popcan", "owner", "app"}
)

type PermissionLevel struct {
	Group   string   `json:"group" enum:"contacts,phone,sms,calendar,camera,mic,location,files,notifications,nearby,activity,sensors"`
	Level   string   `json:"level" enum:"allow,use,ask,deny"`
	Levels  []string `json:"levels"`
	Fixed   bool     `json:"fixed,omitempty"`
	Origin  string   `json:"origin,omitempty" enum:"popcan,owner,app" doc:"Who decided: Popcan's permission policy, the owner, or something on the device; absent when nobody granted the group or the image has no permission policy"`
	Refused bool     `json:"refused,omitempty" doc:"Android refused a grant of the permission policy, or the owner's level couldn't be applied, for the installed version of the app"`
}

type AppPermissions struct {
	Package      string            `json:"package"`
	Permissions  []PermissionLevel `json:"permissions"`
	NotRequested []string          `json:"notRequested"`
}

type AppSize struct {
	Package string `json:"package"`
	App     int64  `json:"app"`
	Data    int64  `json:"data"`
	Cache   int64  `json:"cache"`
}

type AppAccess struct {
	Package                 string   `json:"package"`
	Battery                 string   `json:"battery" enum:"unrestricted,optimized,restricted"`
	BackgroundData          bool     `json:"backgroundData"`
	Overlay                 bool     `json:"overlay"`
	InstallUnknown          bool     `json:"installUnknown"`
	OpenLinks               bool     `json:"openLinks"`
	VerifiedDomains         []string `json:"verifiedDomains"`
	OverlayRequested        bool     `json:"overlayRequested"`
	InstallUnknownRequested bool     `json:"installUnknownRequested"`
	ExactAlarm              *bool    `json:"exactAlarm,omitempty" doc:"Absent on images without the permission policy"`
	ExactAlarmRequested     bool     `json:"exactAlarmRequested,omitempty"`
	Hibernation             *bool    `json:"hibernation,omitempty" doc:"Whether Android may take the app's permissions away and pause it when unused"`
	FullScreen              *bool    `json:"fullScreen,omitempty"`
	FullScreenRequested     bool     `json:"fullScreenRequested,omitempty"`
	AllFiles                *bool    `json:"allFiles,omitempty"`
	AllFilesRequested       bool     `json:"allFilesRequested,omitempty"`
	Links                   *bool    `json:"links,omitempty" doc:"Every web host the app declares opens in it; absent on images without link selection"`
	Domains                 []string `json:"domains,omitempty" doc:"Web hosts the app declares"`
	SelectedDomains         []string `json:"selectedDomains,omitempty" doc:"Declared hosts selected for the app (not verified)"`
}

type AppAccessSet struct {
	Battery        string `json:"battery,omitempty" enum:"unrestricted,optimized,restricted"`
	BackgroundData *bool  `json:"backgroundData,omitempty"`
	Overlay        *bool  `json:"overlay,omitempty"`
	InstallUnknown *bool  `json:"installUnknown,omitempty"`
	OpenLinks      *bool  `json:"openLinks,omitempty"`
	ExactAlarm     *bool  `json:"exactAlarm,omitempty"`
	Hibernation    *bool  `json:"hibernation,omitempty"`
	FullScreen     *bool  `json:"fullScreen,omitempty"`
	AllFiles       *bool  `json:"allFiles,omitempty"`
	Links          *bool  `json:"links,omitempty" doc:"true selects every web host the app declares for it and allows it to open links, false clears the selection"`
}

func CleanPermissions(p AppPermissions, pkg string) (AppPermissions, error) {
	if p.Package != pkg {
		return AppPermissions{}, ErrProtocol
	}
	out := AppPermissions{Package: pkg, Permissions: []PermissionLevel{}, NotRequested: []string{}}
	seen := map[string]bool{}
	for _, e := range capSlice(p.Permissions, len(PermissionGroups)) {
		if !slices.Contains(PermissionGroups, e.Group) || !slices.Contains(PermissionLevels, e.Level) || seen[e.Group] {
			continue
		}
		seen[e.Group] = true
		levels := []string{}
		for _, l := range PermissionLevels {
			if slices.Contains(e.Levels, l) {
				levels = append(levels, l)
			}
		}
		origin := ""
		if slices.Contains(Origins, e.Origin) {
			origin = e.Origin
		}
		out.Permissions = append(out.Permissions, PermissionLevel{Group: e.Group, Level: e.Level, Levels: levels, Fixed: e.Fixed, Origin: origin, Refused: e.Refused})
	}
	for _, g := range PermissionGroups {
		if !seen[g] && slices.Contains(p.NotRequested, g) {
			out.NotRequested = append(out.NotRequested, g)
		}
	}
	slices.SortFunc(out.Permissions, func(a, b PermissionLevel) int {
		return slices.Index(PermissionGroups, a.Group) - slices.Index(PermissionGroups, b.Group)
	})
	return out, nil
}

func CleanAccess(a AppAccess, pkg string) (AppAccess, error) {
	if a.Package != pkg || !slices.Contains(BatteryModes, a.Battery) {
		return AppAccess{}, ErrProtocol
	}
	a.VerifiedDomains = hosts(a.VerifiedDomains)
	if a.Links == nil {
		a.Domains, a.SelectedDomains = nil, nil
		return a, nil
	}
	a.Domains, a.SelectedDomains = hosts(a.Domains), hosts(a.SelectedDomains)
	return a, nil
}

func hosts(in []string) []string {
	out := []string{}
	for _, d := range capSlice(in, maxDomains) {
		if validHost(d) {
			out = append(out, d)
		}
	}
	return out
}

func validHost(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '-' && c != '*' {
			return false
		}
	}
	return true
}

// appParams names an app or its copy. An image that knows no users would act on the main app instead.
func (c *Client) appParams(pkg string, user int) (map[string]any, error) {
	if !ValidPackage(pkg) || !ValidProfileUser(user) {
		return nil, ErrInvalid
	}
	p := map[string]any{"package": pkg}
	if user > 0 {
		if !c.Hello().Has(FeatureAppUsers) {
			return nil, &Error{Code: "unsupported", Message: "the device image keeps no settings per copy"}
		}
		p["user"] = user
	}
	return p, nil
}

func (c *Client) AppPermissions(ctx context.Context, pkg string, user int) (AppPermissions, error) {
	p, err := c.appParams(pkg, user)
	if err != nil {
		return AppPermissions{}, err
	}
	var out AppPermissions
	if err := c.Call(ctx, "apps.permissions", p, &out); err != nil {
		return AppPermissions{}, err
	}
	return CleanPermissions(out, pkg)
}

func (c *Client) SetAppPermission(ctx context.Context, pkg string, user int, group, level string) (AppPermissions, error) {
	if !slices.Contains(PermissionGroups, group) || !slices.Contains(PermissionLevels, level) && level != PermissionDefault {
		return AppPermissions{}, ErrInvalid
	}
	p, err := c.appParams(pkg, user)
	if err != nil {
		return AppPermissions{}, err
	}
	p["group"], p["level"] = group, level
	var out AppPermissions
	if err := c.Call(ctx, "apps.permissions.set", p, &out); err != nil {
		return AppPermissions{}, err
	}
	return CleanPermissions(out, pkg)
}

func (c *Client) SetAppEnabled(ctx context.Context, pkg string, enabled bool) error {
	if !ValidPackage(pkg) {
		return ErrInvalid
	}
	return c.Call(ctx, "apps.enabled.set", map[string]any{"package": pkg, "enabled": enabled}, nil)
}

func (c *Client) AppSize(ctx context.Context, pkg string, user int) (AppSize, error) {
	p, err := c.appParams(pkg, user)
	if err != nil {
		return AppSize{}, err
	}
	delete(p, "package")
	p["packages"] = []string{pkg}
	var out struct {
		Sizes []AppSize `json:"sizes"`
	}
	if err := c.Call(ctx, "apps.sizes", p, &out); err != nil {
		return AppSize{}, err
	}
	for _, s := range capSlice(out.Sizes, 16) {
		if s.Package == pkg {
			if s.App < 0 || s.Data < 0 || s.Cache < 0 {
				return AppSize{}, ErrProtocol
			}
			return s, nil
		}
	}
	return AppSize{}, &Error{Code: "not_found"}
}

func (c *Client) AppAccess(ctx context.Context, pkg string, user int) (AppAccess, error) {
	p, err := c.appParams(pkg, user)
	if err != nil {
		return AppAccess{}, err
	}
	var out AppAccess
	if err := c.Call(ctx, "apps.access", p, &out); err != nil {
		return AppAccess{}, err
	}
	return CleanAccess(out, pkg)
}

func (c *Client) SetAppAccess(ctx context.Context, pkg string, user int, s AppAccessSet) (AppAccess, error) {
	if s.Battery != "" && !slices.Contains(BatteryModes, s.Battery) {
		return AppAccess{}, ErrInvalid
	}
	p, err := c.appParams(pkg, user)
	if err != nil {
		return AppAccess{}, err
	}
	named := len(p)
	if s.Battery != "" {
		p["battery"] = s.Battery
	}
	for k, v := range map[string]*bool{
		"backgroundData": s.BackgroundData, "overlay": s.Overlay, "installUnknown": s.InstallUnknown, "openLinks": s.OpenLinks,
		"exactAlarm": s.ExactAlarm, "hibernation": s.Hibernation, "fullScreen": s.FullScreen, "allFiles": s.AllFiles,
	} {
		if v != nil {
			p[k] = *v
		}
	}
	if s.Links != nil {
		if !c.Hello().Has(FeatureLinkSelection) {
			return AppAccess{}, &Error{Code: "unknown_method", Message: "the device image can't select links"}
		}
		p["links"] = *s.Links
	}
	if len(p) == named {
		return AppAccess{}, ErrInvalid
	}
	var out AppAccess
	if err := c.Call(ctx, "apps.access.set", p, &out); err != nil {
		return AppAccess{}, err
	}
	return CleanAccess(out, pkg)
}
