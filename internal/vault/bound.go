package vault

import (
	"slices"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store/db"
)

// noProfile stands for the profiles of an entry that lost its last one. No profile of the phone has this number.
const noProfile = -1

// bound is where an entry may be used: in its apps, everywhere without any, and nowhere while it is unplaced.
type bound struct {
	apps     []string
	unplaced bool
}

func boundTo(r db.StashEntry) bound { return bound{listOf(r.Apps), r.Unplaced == 1} }

func (b bound) profiles() []int {
	if b.unplaced {
		return []int{noProfile}
	}
	return profilesOf(b.apps)
}

func (b bound) in(profile int) bool { return offeredIn(b.profiles(), profile) }

// usable goes by the bindings to the app itself, and by all of them when there is none.
func (b bound) usable(pkg string, user int) bool {
	there := slices.DeleteFunc(slices.Clone(b.apps), func(a string) bool {
		p, _, _, ok := loginApp(a)
		return !ok || p != pkg
	})
	if len(there) == 0 {
		return b.in(user)
	}
	return offeredIn(profilesOf(there), user)
}

// usableAt is usable for an app as FormatAppTarget writes it, or without one for the browser of the main profile.
func (b bound) usableAt(app string) bool {
	if app == "" {
		return b.in(0)
	}
	pkg, user, ok := deviceapi.ParseAppTarget(app)
	return ok && b.usable(pkg, user)
}

// unplacedBy says whether an entry with these apps and sites is unplaced after an edit: when its last app goes and it was
// for certain profiles alone or has no site either. It stays so until it gets an app.
func (b bound) unplacedBy(apps, sites []string) bool {
	if len(apps) > 0 {
		return false
	}
	return b.unplaced || len(b.apps) > 0 && (len(sites) == 0 || len(b.profiles()) > 0)
}
