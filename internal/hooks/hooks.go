package hooks

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/textcap"
)

var ErrFilter = errors.New("hooks: invalid filter")

const (
	Notification = "notification"
	Mail         = "mail"
	SMS          = "sms"
	Call         = "call"
	AppUpdated   = "app-updated"

	MaxValues = 8
	MinWord   = 3
	MaxWord   = 60
	MaxFrom   = 254
	MaxText   = 4000
	MaxTitle  = 300
	maxField  = 320
)

// Kinds are the events something can wait for. Their names are all the run, the Inbox and the audit log ever tell.
var Kinds = []string{Notification, Mail, SMS, Call, AppUpdated}

var needs = map[string]string{Notification: "notifications", Mail: "mail", SMS: "sms", Call: "calls", AppUpdated: "devices"}

// Need is the right to read the content of a kind of event.
func Need(kind string) string { return needs[kind] }

// Filter picks events. Every list matches with any of its values; app, from and words must all match.
type Filter struct {
	On    string   `json:"on" enum:"notification,mail,sms,call,app-updated" doc:"The kind of event"`
	App   string   `json:"app,omitempty" maxLength:"255" doc:"The app of a notification or an update, required for both"`
	From  []string `json:"from,omitempty" doc:"Who it is from: a mail address or @domain, a phone number or sender name, or the sender or title of a notification"`
	Words []string `json:"words,omitempty" doc:"Text the subject, title or message has, without regard to case"`
}

func bad(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrFilter, fmt.Sprintf(format, a...))
}

var mailFrom = regexp.MustCompile(`^[^@\s<>"]{0,64}@([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func values(what string, in []string, lo, hi int) ([]string, error) {
	if len(in) > MaxValues {
		return nil, bad("%s takes at most %d values", what, MaxValues)
	}
	var out []string
	for _, v := range in {
		v = strings.ToLower(strings.Join(strings.Fields(v), " "))
		if n := len([]rune(v)); n < lo || n > hi || textcap.Line(v, hi) != v || strings.ContainsAny(v, `,"`) {
			return nil, bad("%s takes text of %d to %d characters without commas and quotes", what, lo, hi)
		}
		out = append(out, v)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// Valid answers the filter in its one stored form. It has to be narrow: an app for what an app does, a sender or words for what people write.
func (f Filter) Valid() (Filter, error) {
	if !slices.Contains(Kinds, f.On) {
		return f, bad("on is one of %s", strings.Join(Kinds, ", "))
	}
	if f.On == Notification || f.On == AppUpdated {
		if !deviceapi.ValidPackage(f.App) {
			return f, bad("%s needs app, the package it is about", f.On)
		}
	} else if f.App != "" {
		return f, bad("%s takes no app", f.On)
	}
	var err error
	if f.From, err = values("from", f.From, 2, MaxFrom); err != nil {
		return f, err
	}
	if f.Words, err = values("words", f.Words, MinWord, MaxWord); err != nil {
		return f, err
	}
	switch f.On {
	case AppUpdated:
		if len(f.From)+len(f.Words) > 0 {
			return f, bad("%s takes only app", f.On)
		}
	case Mail, SMS, Call:
		if len(f.From)+len(f.Words) == 0 {
			return f, bad("%s needs from or words, so that it does not get everything", f.On)
		}
	}
	if f.On == Mail && slices.ContainsFunc(f.From, func(v string) bool { return !mailFrom.MatchString(v) }) {
		return f, bad("from of mail is an address or @domain")
	}
	return f, nil
}

func digits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

func sameNumber(a, b string) bool {
	if strings.Trim(a+b, "+-.() 0123456789") != "" {
		return false
	}
	x, y := digits(a), digits(b)
	return len(x) > 2 && x == y
}

func (f Filter) from(e Event) bool {
	if len(f.From) == 0 {
		return true
	}
	return slices.ContainsFunc(f.From, func(want string) bool {
		switch e.Kind {
		case Mail:
			got := strings.ToLower(e.From)
			if strings.HasPrefix(want, "@") {
				return strings.HasSuffix(got, want)
			}
			return got == want
		case Notification:
			return slices.ContainsFunc(append([]string{e.Title, e.From}, e.Senders...), func(got string) bool { return strings.EqualFold(strings.TrimSpace(got), want) })
		}
		return strings.EqualFold(e.From, want) || sameNumber(e.From, want)
	})
}

func (f Filter) Match(e Event) bool {
	if f.On != e.Kind || f.App != "" && f.App != e.App || !f.from(e) {
		return false
	}
	if len(f.Words) == 0 {
		return true
	}
	text := strings.ToLower(strings.Join(strings.Fields(notes.ReplaceAllString(e.Title+" "+e.Text, "\x00")), " "))
	return slices.ContainsFunc(f.Words, func(w string) bool { return strings.Contains(text, w) })
}

func quoted(in []string) string {
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = strconv.Quote(v)
	}
	return strings.Join(out, " or ")
}

var names = map[string]string{Notification: "a notification", Mail: "a mail", SMS: "an SMS", Call: "a call is written down", AppUpdated: "an update"}

// Text says in plain words what the filter lets through.
func (f Filter) Text() string {
	out := names[f.On]
	if f.On == AppUpdated {
		return "an update of " + f.App
	}
	if f.App != "" {
		out += " of " + f.App
	}
	if len(f.From) > 0 {
		out += " from " + strings.Join(f.From, " or ")
	}
	if len(f.Words) > 0 {
		out += " with " + quoted(f.Words)
	}
	return out
}

// Key tells one filter from another.
func (f Filter) Key() string {
	b, _ := json.Marshal(f)
	return string(b)
}

// Parse reads a stored filter; one that cannot be read matches nothing.
func Parse(s string) (Filter, bool) {
	var f Filter
	if json.Unmarshal([]byte(s), &f) != nil {
		return Filter{}, false
	}
	f, err := f.Valid()
	return f, err == nil
}

// Event is something that happened, as the function or the agent it starts gets it. Everything in it but Kind, ID, At and
// App comes from outside.
type Event struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	// At is in milliseconds.
	At    int64  `json:"at"`
	App   string `json:"app,omitempty"`
	From  string `json:"from,omitempty"`
	Name  string `json:"name,omitempty"`
	To    string `json:"to,omitempty"`
	Title string `json:"title,omitempty"`
	Text  string `json:"text,omitempty"`
	// Code says that a one-time code was taken out of the text; codes.wait has it.
	Code            bool   `json:"code,omitempty"`
	Version         string `json:"version,omitempty"`
	VersionCode     int64  `json:"versionCode,omitempty"`
	PreviousVersion string `json:"previousVersion,omitempty"`
	PreviousCode    int64  `json:"previousCode,omitempty"`
	Seconds         int    `json:"seconds,omitempty"`

	// Senders are the people of a conversation in a notification, for the filter only.
	Senders []string `json:"-"`
}

var (
	link = regexp.MustCompile(`(?i)https?://[^\s<>"']+`)
	// notes are what hide puts in place of a secret. The sender never wrote them, so no word of a filter finds them.
	notes = regexp.MustCompile(`<code \d+>|<link>`)
)

func spaced(code string) *regexp.Regexp {
	var parts []string
	for _, r := range code {
		if r != ' ' && r != '-' {
			parts = append(parts, regexp.QuoteMeta(string(r)))
		}
	}
	return regexp.MustCompile(strings.Join(parts, `[ \-]?`))
}

// maxCodes is more codes than a text of MaxText can hold.
const maxCodes = MaxText / 4

// hide takes one-time codes and the secret parts of links out of a text: who wants a code asks for it by the rules of codes.
func hide(text, code string) (string, bool) {
	found := false
	for range maxCodes {
		given := code != ""
		if !given {
			code = msgscan.Suspect(text)
		}
		n := len(strings.NewReplacer(" ", "", "-", "").Replace(code))
		if n == 0 {
			break
		}
		next := spaced(code).ReplaceAllString(text, "<code "+strconv.Itoa(n)+">")
		if next == text && !given {
			break
		}
		found = found || next != text
		text, code = next, ""
	}
	return link.ReplaceAllStringFunc(text, func(u string) string {
		if m := msgscan.MaskURL(u); m != "" {
			return m
		}
		return "<link>"
	}), found
}

// Clean caps what came from outside and takes codes and the secret parts of links out. code is what was found already.
func (e Event) Clean(code string) Event {
	const gap = "\n\x01\n"
	e.Title, e.Text = textcap.Line(e.Title, MaxTitle), textcap.Clean(e.Text, MaxText)
	both, found := hide(e.Title+gap+e.Text, code)
	title, text, ok := strings.Cut(both, gap)
	if !ok {
		title, text = "", both
	}
	e.Title, e.Text, e.Code = title, text, e.Code || found
	for _, v := range []*string{&e.From, &e.Name} {
		if len(code) > 3 && !sameNumber(*v, code) {
			*v = spaced(code).ReplaceAllString(*v, "<code>")
		}
	}
	for _, v := range []*string{&e.App, &e.From, &e.Name, &e.To, &e.Version, &e.PreviousVersion} {
		*v = textcap.Line(*v, maxField)
	}
	e.ID = textcap.Line(e.ID, maxField)
	return e
}
