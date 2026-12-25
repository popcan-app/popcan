package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

// plainName keeps of a name an app chose only letters, digits and marks no sentence can be made of: agents read it in Popcan's own words.
func plainName(s string, most int) string {
	s = strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || strings.ContainsRune("._+-", r) {
			return r
		}
		return -1
	}, s)
	return s[:min(len(s), most)]
}

func appVersion(name string, code int64) string {
	name = plainName(name, 40)
	switch {
	case code == 0:
		return name
	case name == "":
		return fmt.Sprintf("(%d)", code)
	}
	return fmt.Sprintf("%s (%d)", name, code)
}

// skillAppVersion is the installed version of the app a skill works with, as the phone last named it.
func (a *App) skillAppVersion(ctx context.Context, slug string) string {
	v, err := a.Store.Q.SkillAppVersion(ctx, db.SkillAppVersionParams{Slug: slug, Device: fleet.PhoneID})
	if err != nil {
		return ""
	}
	return appVersion(v.VersionName, v.VersionCode)
}

const (
	maxFactHosts     = 12
	maxFactDatabases = 12
)

// appFacts is what the server already knows of an app; it asks the phone nothing.
func (a *App) appFacts(ctx context.Context, slug, pkg string) skills.AppFacts {
	f := skills.AppFacts{Version: a.skillAppVersion(ctx, slug)}
	if !a.Settings.Bool(ctx, "privacy.agentData") {
		return f
	}
	if a.Apps != nil {
		if ok, err := a.Apps.AgentsAllowed(ctx, pkg); err != nil || !ok {
			return f
		}
	}
	if a.Network != nil {
		for _, h := range a.Network.Capture(ctx, pkg).Pinned {
			if n := plainName(h, 100); n == h && len(f.Undecrypted) < maxFactHosts {
				f.Undecrypted = append(f.Undecrypted, n)
			}
		}
	}
	if a.Agents.Live != nil {
		for _, d := range a.Agents.Live.Known(pkg) {
			if n := plainName(d, 80); n == d && len(f.Databases) < maxFactDatabases {
				f.Databases = append(f.Databases, n)
			}
		}
	}
	return f
}
