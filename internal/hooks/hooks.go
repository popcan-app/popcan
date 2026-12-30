package hooks

import (
	"cmp"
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
	File         = "file"

	MaxValues = 8
	MinWord   = 3
	MaxWord   = 60
	MaxFrom   = 254
	MaxText   = 4000
	MaxTitle  = 300
	maxField  = 320
)

// Kinds are the events something can wait for. Their names are all the run, the Inbox and the audit log ever tell.
var Kinds = []string{Notification, Mail, SMS, Call, AppUpdated, File}

var needs = map[string]string{Notification: "notifications", Mail: "mail", SMS: "sms", Call: "calls", AppUpdated: "devices", File: "files.read"}

// FileKinds are how a file came to the phone.
var FileKinds = []string{"print", "download", "saved"}

// Need is the right to read the content of a kind of event.
func Need(kind string) string { return needs[kind] }

// Filter picks events. Every list matches with any of its values; app, from and words must all match.
type Filter struct {
	On    string   `json:"on" enum:"notification,mail,sms,call,app-updated,file" doc:"The kind of event"`
	App   string   `json:"app,omitempty" maxLength:"259" doc:"The app of a notification or an update, required for both, or the app that saved a file. A notification of its copy in the Android profile 10 is of com.example.shop@10 and matches nothing else"`
	From  []string `json:"from,omitempty" doc:"Who it is from: a mail address or @domain, a phone number or sender name, or the sender or title of a notification"`
	Words []string `json:"words,omitempty" doc:"Text the subject, title or message has, or the name of a file, without regard to case"`
	Kind  string   `json:"kind,omitempty" enum:"print,download,saved" doc:"How a file came: printed, downloaded, or saved by an app. For files only"`
	Type  string   `json:"type,omitempty" maxLength:"100" doc:"The type of a file, such as application/pdf or image/*. For files only"`
}

func bad(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrFilter, fmt.Sprintf(format, a...))
}

var fileType = regexp.MustCompile(`^[a-z0-9][a-z0-9.+-]{0,40}/(\*|[a-z0-9][a-z0-9.+-]{0,60})$`)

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
	if f.On == File {
		if _, _, ok := deviceapi.ParseAppTarget(f.App); f.App != "" && !ok {
			return f, bad("app of a file is the package that saved it")
		}
		if f.Kind != "" && !slices.Contains(FileKinds, f.Kind) {
			return f, bad("kind of a file is one of %s", strings.Join(FileKinds, ", "))
		}
		if f.Type = strings.ToLower(f.Type); f.Type != "" && !fileType.MatchString(f.Type) {
			return f, bad("type of a file is one such as application/pdf or image/*")
		}
		if len(f.From) > 0 {
			return f, bad("%s takes no from", f.On)
		}
	} else if f.Kind != "" || f.Type != "" {
		return f, bad("%s takes no kind and no type", f.On)
	}
	switch {
	case f.On == File:
	case f.On == Notification || f.On == AppUpdated:
		if _, user, ok := deviceapi.ParseAppTarget(f.App); !ok || user > 0 && f.On == AppUpdated {
			return f, bad("%s needs app, the package it is about", f.On)
		}
	case f.App != "":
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
	case File:
		if f.App == "" && len(f.Words) == 0 && f.Type == "" && (f.Kind == "" || f.Kind == "saved") {
			return f, bad("%s needs app, type, words, or the kind print or download, so that it does not get everything", f.On)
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

func (f Filter) ofType(got string) bool {
	if f.Type == "" || f.Type == got {
		return true
	}
	family, all := strings.CutSuffix(f.Type, "*")
	return all && strings.HasPrefix(got, family)
}

func (f Filter) Match(e Event) bool {
	if f.On != e.Kind || f.App != "" && f.App != e.App || !f.from(e) || f.Kind != "" && f.Kind != e.Saved || !f.ofType(e.Type) {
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

var names = map[string]string{Notification: "a notification", Mail: "a mail", SMS: "an SMS", Call: "a call is written down", AppUpdated: "an update", File: "a new file"}

var fileNames = map[string]string{"print": "a printed file", "download": "a downloaded file", "saved": "a file an app saved"}

// Text says in plain words what the filter lets through.
func (f Filter) Text() string {
	out := names[f.On]
	if f.On == AppUpdated {
		return "an update of " + f.App
	}
	if f.On == File {
		out = cmp.Or(fileNames[f.Kind], out)
	}
	if f.App != "" {
		app, user, _ := deviceapi.ParseAppTarget(f.App)
		out += " of " + cmp.Or(app, f.App)
		if user > 0 {
			out += " in the Android profile " + strconv.Itoa(user)
		}
	}
	if len(f.From) > 0 {
		out += " from " + strings.Join(f.From, " or ")
	}
	if f.Type != "" {
		out += " of the type " + f.Type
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
	// Path, Type, Size, Saved and Profile are of a file; its name is the title.
	Path    string `json:"path,omitempty"`
	Type    string `json:"type,omitempty"`
	Size    int64  `json:"size,omitempty"`
	Saved   string `json:"saved,omitempty"`
	Profile int    `json:"profile,omitempty"`

	// Senders are the people of a conversation in a notification, for the filter only.
	Senders []string `json:"-"`
}

// notes are what Clean puts in place of a secret. The sender never wrote them, so no word of a filter finds them.
var notes = regexp.MustCompile(`<code \d+>|<link>`)

// Clean caps what came from outside and takes codes and the secret parts of links out. code is what was found already.
func (e Event) Clean(code string) Event {
	if e.Kind == File {
		// The name of a file is no message, and one that was changed would name no file.
		e.Title, e.App, e.ID, e.Type = textcap.Line(e.Title, MaxTitle), textcap.Line(e.App, maxField), textcap.Line(e.ID, maxField), textcap.Line(e.Type, maxField)
		return e
	}
	const gap = "\n\x01\n"
	e.Title, e.Text = textcap.Line(e.Title, MaxTitle), textcap.Clean(e.Text, MaxText)
	both, found := msgscan.Hide(e.Title+gap+e.Text, code, true)
	title, text, ok := strings.Cut(both, gap)
	if !ok {
		title, text = "", both
	}
	e.Title, e.Text, e.Code = title, text, e.Code || found
	for _, v := range []*string{&e.From, &e.Name} {
		if len(code) > 3 && !sameNumber(*v, code) {
			*v = msgscan.Cut(*v, code, "<code>")
		}
	}
	for _, v := range []*string{&e.App, &e.From, &e.Name, &e.To, &e.Version, &e.PreviousVersion} {
		*v = textcap.Line(*v, maxField)
	}
	e.ID = textcap.Line(e.ID, maxField)
	return e
}
