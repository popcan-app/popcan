package signals

import (
	"cmp"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/msgscan"
)

const (
	Likely      = 0.7
	Maybe       = 0.4
	Exact       = 1.0
	recentFor   = 3 * time.Minute
	weightApp   = 0.5
	weightHost  = 0.4
	weightTyped = 0.4
	weightAsked = 0.3
	weightSoon  = 0.2
	// weightStarted is enough alone, and enough to win over another work that waits for something like it.
	weightStarted = 0.8
	// weightGiven is an address made for the work: nobody else was told it.
	weightGiven = 0.9
)

var authPaths = []string{"/otp", "/verify", "/2fa", "/login", "/signin", "/sign-in", "/auth"}

// rec is what routing knows about a signal.
type rec struct {
	ref       string
	kind      string
	channel   string
	at        time.Time
	sender    string
	mailbox   string
	line      string
	number    string
	app       string
	hasCode   bool
	hasLink   bool
	addresses []string
	hosts     []string
	// told: the phone tells copies apart, so an app without a profile is the main one.
	told bool
}

type expect struct {
	q     Query
	at    time.Time
	until time.Time
}

type typed struct {
	value string
	at    time.Time
}

type candidate struct {
	work    string
	access  Access
	apps    []string
	expects []expect
	typed   []typed
	flows   []Flow
	started string
	given   []learned
	began   time.Time
}

// since is when the work could first be meant by a message: when it last typed the address the message came to, else when
// it was given that address, else when it began.
func (c candidate) since(r rec) time.Time {
	if r.channel == ChannelCall || c.started != "" && c.started == r.channel+":"+r.ref {
		return time.Time{}
	}
	var asked time.Time
	for _, t := range c.typed {
		if t.at.After(asked) && slices.ContainsFunc(r.addresses, func(a string) bool { return sameAddress(a, t.value) }) {
			asked = t.at
		}
	}
	if !asked.IsZero() {
		return asked
	}
	for _, g := range c.given {
		if meant(r.addresses, []string{g.value}) {
			return g.at
		}
	}
	return c.began
}

func (c candidate) awaits(r rec) bool {
	since := c.since(r)
	return since.IsZero() || r.at.Unix() >= since.Unix()
}

// keys are the server-level resources a signal was sent to, most specific first.
func (r rec) keys() []string {
	var out []string
	switch r.channel {
	case ChannelSMS:
		if r.number != "" {
			out = append(out, "line:"+r.number)
		}
		if r.line != "" {
			out = append(out, "line:"+r.line)
		}
	case ChannelMail:
		for _, a := range r.addresses {
			out = append(out, "alias:"+a)
		}
		if r.mailbox != "" {
			out = append(out, "account:"+r.mailbox)
		}
	}
	return out
}

func holdsApp(apps []string, r rec) bool {
	app := r.app
	if app == "" {
		return false
	}
	if slices.Contains(apps, app) {
		return true
	}
	if !r.told && !strings.Contains(app, "@") {
		for _, a := range apps {
			if pkg, _, ok := deviceapi.ParseAppTarget(a); ok && pkg == app {
				return true
			}
		}
	}
	return false
}

// eligible: a candidate the owner's settings already let read this channel. Scoring only
// chooses among these and never widens access.
func eligible(c candidate, r rec) bool {
	switch r.channel {
	case ChannelMail:
		return c.access.Mail && (len(c.access.Mailboxes) == 0 || slices.Contains(c.access.Mailboxes, r.mailbox))
	case ChannelSMS:
		return c.access.SMS
	case ChannelNotification:
		return c.access.Notifications || holdsApp(c.apps, r)
	case ChannelCall:
		return true
	}
	return false
}

func (q Query) matches(r rec) bool {
	switch q.Kind {
	case KindOTP:
		if !r.hasCode {
			return false
		}
	case KindLink:
		if !r.hasLink {
			return false
		}
	}
	return (q.Channel == "" || q.Channel == r.channel) && (q.App == "" || q.App == r.app) &&
		(q.From == "" || strings.Contains(strings.ToLower(r.sender), strings.ToLower(q.From)))
}

func score(r rec, c candidate) (float64, []string) {
	s := 0.0
	var why []string
	if r.channel == ChannelNotification && holdsApp(c.apps, r) {
		s += weightApp
		why = append(why, "notification from "+r.app+" leased by it")
	}
	if c.started != "" && c.started == r.channel+":"+r.ref {
		s += weightStarted
		why = append(why, "started by it")
	}
	if meant(r.addresses, before(c.given, r.at)) {
		s += weightGiven
		why = append(why, "sent to an address made for it")
	}
	if h, ok := sharedHost(r.hosts, c.flows); ok && !elsewhere(r, c) {
		s += weightHost
		why = append(why, "sender ~ "+h+" in its flows")
	}
	if slices.ContainsFunc(c.typed, func(t typed) bool { return t.to(r) }) {
		s += weightTyped
		why = append(why, "recipient typed by it")
	}
	if slices.ContainsFunc(c.expects, func(e expect) bool {
		return !r.at.Before(e.at.Add(-recentFor)) && !r.at.After(e.until) && e.q.matches(r)
	}) {
		s += weightAsked
		why = append(why, "it waits for this")
	}
	if w, ok := soonAfter(r, c); ok {
		s += weightSoon
		why = append(why, w)
	}
	return math.Round(min(s, 1)*100) / 100, why
}

func signsIn(f Flow) bool {
	return f.Method == http.MethodPost && slices.ContainsFunc(authPaths, func(p string) bool { return strings.Contains(strings.ToLower(f.Path), p) })
}

// knows says that the mail came to an address the work typed or was given before.
func (c candidate) knows(r rec) bool {
	return slices.ContainsFunc(c.typed, func(t typed) bool { return t.to(r) }) || meant(r.addresses, before(c.given, r.at))
}

func (t typed) to(r rec) bool {
	return slices.ContainsFunc(r.addresses, func(a string) bool { return sameAddress(a, t.value) })
}

func (t typed) recent(at time.Time) bool { return !t.at.After(at) && at.Sub(t.at) <= recentFor }

// elsewhere says that the mail came to another address than the one the work has just typed.
func elsewhere(r rec, c candidate) bool {
	return r.channel == ChannelMail && named(r.addresses) && !c.knows(r) &&
		slices.ContainsFunc(c.typed, func(t typed) bool { return strings.Contains(t.value, "@") && t.recent(r.at) })
}

func soonAfter(r rec, c candidate) (string, bool) {
	// Without a recipient nobody can say that the mail went to another address.
	anyone := r.channel != ChannelMail || !named(r.addresses)
	if anyone || c.knows(r) {
		for _, f := range c.flows {
			if signsIn(f) && !f.At.After(r.at) && r.at.Sub(f.At) <= recentFor {
				return strconv.Itoa(int(r.at.Sub(f.At).Seconds())) + " s after POST " + f.Path, true
			}
		}
	}
	for _, t := range c.typed {
		if t.recent(r.at) && (anyone || t.to(r)) {
			return strconv.Itoa(int(r.at.Sub(t.at).Seconds())) + " s after it typed an address", true
		}
	}
	return "", false
}

func named(addresses []string) bool {
	return slices.ContainsFunc(addresses, func(a string) bool { return strings.Contains(a, "@") })
}

func sharedHost(hosts []string, flows []Flow) (string, bool) {
	for _, h := range hosts {
		for _, f := range flows {
			if sameSite(h, f.Host) {
				return h, true
			}
		}
	}
	return "", false
}

func sameSite(a, b string) bool {
	return a != "" && b != "" && msgscan.Site(a) == msgscan.Site(b)
}

func meant(to, given []string) bool {
	return slices.ContainsFunc(to, func(a string) bool {
		return slices.ContainsFunc(given, func(g string) bool { return strings.EqualFold(a, g) })
	})
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func sameAddress(a, b string) bool {
	if strings.Contains(a, "@") || strings.Contains(b, "@") {
		return strings.EqualFold(a, b)
	}
	da, db := digits(a), digits(b)
	if len(da) < 7 || len(db) < 7 {
		return false
	}
	return strings.HasSuffix(da, db) || strings.HasSuffix(db, da)
}

type routed struct {
	work  string
	score float64
	why   []string
}

// route picks the work a signal belongs to: the holder of the line, alias or mailbox it was
// sent to, else the single best eligible candidate scoring at least Maybe. A tie goes to
// nobody.
func route(r rec, holders map[string]string, cands []candidate) routed {
	if r.channel == ChannelCall {
		return routed{}
	}
	for _, k := range r.keys() {
		if w := holders[k]; w != "" {
			return routed{work: w, score: Exact, why: []string{"recipient " + k + " held by " + w}}
		}
	}
	var scored []routed
	for _, c := range cands {
		if !eligible(c, r) {
			continue
		}
		s, why := score(r, c)
		scored = append(scored, routed{work: c.work, score: s, why: why})
	}
	slices.SortFunc(scored, func(a, b routed) int { return cmp.Or(cmp.Compare(b.score, a.score), strings.Compare(a.work, b.work)) })
	if len(scored) == 0 || scored[0].score < Maybe || len(scored) > 1 && scored[1].score == scored[0].score {
		return routed{}
	}
	return scored[0]
}
