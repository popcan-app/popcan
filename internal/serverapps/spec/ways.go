package spec

import (
	"regexp"
	"slices"
	"strings"
)

// PopcanHost is what Popcan is called in the network of an app. No service and no other name in a file may be this.
const PopcanHost = "popcan.internal"

// Way is something of Popcan an app reaches at PopcanHost.
type Way struct {
	Name string
	Port int
}

// WayStorage are the buckets of the app.
const WayStorage = "storage"

var ways = []struct {
	Way
	used func(p Plan) bool
}{
	{Way{WayStorage, 9000}, func(p Plan) bool { return slices.ContainsFunc(p.Storage, func(s Storage) bool { return s.Use }) }},
	{Way{WaySignIn, 9001}, func(p Plan) bool { return p.OneSignIn != nil && p.OneSignIn.Use }},
	{Way{WayMessages, MessagesPort}, func(p Plan) bool { return slices.Contains(p.Opens, WayMessages) }},
	{Way{WayMail, MailPort}, func(p Plan) bool { return slices.Contains(p.Opens, WayMail) }},
}

// AllWays are all there are.
func AllWays() []Way {
	out := []Way{}
	for _, w := range ways {
		out = append(out, w.Way)
	}
	return out
}

// Ways are those the plan uses. An app without one hears nothing of PopcanHost.
func (p Plan) Ways() []Way {
	out := []Way{}
	for _, w := range ways {
		if w.used(p) {
			out = append(out, w.Way)
		}
	}
	return out
}

// The values of the sign-in with Popcan. GivenScheme is http or https, the first part of the address of the app, and http while
// it has none.
const (
	GivenIssuer = "PopcanSignInIssuer"
	GivenClient = "PopcanSignInClient"
	GivenSecret = "PopcanSignInSecret"
	GivenScheme = "PopcanScheme"
)

// MaxStorage is how many buckets one app has at most.
const MaxStorage = 4

// Storage is one kind of files of an app. Set is what each service gets once Use says that they go into a bucket.
type Storage struct {
	Name    string           `json:"name"`
	Ask     string           `json:"ask"`
	Needed  bool             `json:"needed"`
	Browser bool             `json:"browser"`
	Set     map[string][]Var `json:"set"`
	Use     bool             `json:"use"`
}

var (
	slotForm  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,30}$`)
	givenForm = regexp.MustCompile(`^Popcan[A-Za-z0-9_]{1,80}$`)
)

func ValidSlot(name string) bool { return slotForm.MatchString(name) }

func storageOK(p Plan) bool {
	if len(p.Storage) > MaxStorage {
		return false
	}
	for i, s := range p.Storage {
		if !ValidSlot(s.Name) || slices.ContainsFunc(p.Storage[:i], func(o Storage) bool { return o.Name == s.Name }) {
			return false
		}
		for name := range s.Set {
			if _, ok := p.Service(name); !ok {
				return false
			}
		}
	}
	return true
}

// Given are the names of the values Popcan gives the services of the plan, in order.
func (p Plan) Given() []string {
	out := []string{}
	for _, t := range p.Texts() {
		for _, x := range t {
			if x.Given != "" {
				out = append(out, x.Given)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

const ownPrefix = "popcan-"

// HiddenApp is the name of an app Popcan runs for itself. It is in no list, and no app of the owner gets such a name.
func HiddenApp(what, id string) string { return ownPrefix + what + "-" + id }

// PopcansOwn says that a name belongs to Popcan.
func PopcansOwn(app string) bool { return app == "popcan" || strings.HasPrefix(app, ownPrefix) }
