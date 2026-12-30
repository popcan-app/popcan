package declare

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/hooks"
)

// NewerImage is why something declared has no effect yet.
const NewerImage = "needs a newer device image"

// line is one declared thing in plain words. Adding one that grants waits for the owner, and so does taking away one that limits.
type line struct {
	text   string
	grants bool
	limits bool
	missed bool
}

func list(in []string) string {
	if len(in) < 2 {
		return strings.Join(in, "")
	}
	return strings.Join(in[:len(in)-1], ", ") + " and " + in[len(in)-1]
}

func (s DeclaredSlot) places() []string { return append(slices.Clone(s.Apps), s.Sites...) }

func (s DeclaredSlot) words() string {
	out := "Uses the " + s.Kind + " " + strconv.Quote(s.Title)
	if s.Kind != KindCard {
		out += " (" + list(s.Fields) + ")"
	}
	out += " in " + list(s.places()) + ", Stash slot " + s.Key
	if s.PerProfile {
		out += ", one for each Android profile"
	}
	return out
}

func (n DeclaredNetwork) lines() []line {
	var out []line
	if n.Transport == Offline {
		out = append(out, line{text: n.App + " has no network", limits: true})
	} else if n.Transport != "" {
		name := map[string]string{Cellular: "mobile data", WiFi: "Wi-Fi"}[n.Transport]
		out = append(out, line{text: n.App + " sees " + name, grants: true, missed: true})
	}
	if n.Country != "" {
		out = append(out, line{text: n.App + " sees a mobile network of " + n.Country, grants: true, missed: true})
	}
	if n.Operator != "" {
		out = append(out, line{text: n.App + " sees the operator " + strconv.Quote(n.Operator), grants: true, missed: true})
	}
	if n.Exit() {
		what := "an exit"
		if n.ExitCountry != "" {
			what += " in " + n.ExitCountry
		}
		if n.ExitTag != "" {
			what += " tagged " + n.ExitTag
		}
		out = append(out, line{text: n.App + " goes out through " + what, grants: true, limits: true})
		switch n.WhenUnavailable {
		case WhenDirect:
			out = append(out, line{text: n.App + " goes out directly, with your own address, when no such exit is up", grants: true})
		case WhenWait:
			out = append(out, line{text: n.App + " is cut off and runs wait a while when no such exit is up", limits: true})
		default:
			out = append(out, line{text: n.App + " is cut off when no such exit is up", limits: true})
		}
	}
	if n.Inspect != nil {
		if *n.Inspect {
			out = append(out, line{text: "The traffic of " + n.App + " should be inspected; your own choice comes first", limits: true})
		} else {
			out = append(out, line{text: "The traffic of " + n.App + " is not inspected, unless you chose otherwise", grants: true})
		}
	}
	return out
}

func (m DeclaredMedia) lines() []line {
	var out []line
	switch m.Camera {
	case MediaDisabled:
		out = append(out, line{text: m.App + " cannot use the camera", limits: true})
	case MediaBlack:
		out = append(out, line{text: m.App + " sees a black picture in the camera", limits: true, missed: true})
	case MediaOnDemand:
		out = append(out, line{text: m.App + " gets the camera when a skill uses it", grants: true})
	}
	switch m.Microphone {
	case MediaDisabled:
		out = append(out, line{text: m.App + " cannot use the microphone", limits: true})
	case MediaSilent:
		out = append(out, line{text: m.App + " hears silence in the microphone", limits: true, missed: true})
	case MediaOnDemand:
		out = append(out, line{text: m.App + " gets the microphone when a skill uses it", grants: true})
	}
	if m.Audio == AudioMuted {
		out = append(out, line{text: m.App + " makes no sound", missed: true})
	}
	if d := m.Display; d != nil {
		out = append(out, line{text: fmt.Sprintf("Runs use a screen of %d × %d at %d dpi", d.Width, d.Height, d.DPI), grants: true})
		if d.MaxFPS > 0 {
			out = append(out, line{text: fmt.Sprintf("That screen shows at most %d frames a second", d.MaxFPS), missed: true})
		}
	}
	return out
}

func (b DeclaredBackup) lines() []line {
	var out []line
	if b.NoDatabases {
		out = append(out, line{text: "The skill's databases are left out of backups", grants: true})
	}
	for _, g := range b.Storage {
		out = append(out, line{text: "Backups take the stored files " + g, grants: true})
	}
	for _, a := range b.Apps {
		for _, f := range a.Paths {
			out = append(out, line{text: "Backups take " + f + " of " + a.App + " from the phone", grants: true})
		}
	}
	for _, s := range b.BrowserSessions {
		out = append(out, line{text: "Backups take the browser session " + s, grants: true, missed: true})
	}
	return out
}

func (h DeclaredHook) words() string {
	out := "Starts " + h.Run + " on " + h.Text()
	if h.FromSetting != "" {
		out += " from whom the setting " + h.FromSetting + " names"
	}
	if h.WordsSetting != "" {
		out += " with the words of the setting " + h.WordsSetting
	}
	if h.On == hooks.File {
		return out + " and gives it the name and place"
	}
	if h.On != hooks.AppUpdated {
		out += " and gives it the text"
	}
	return out
}

func (d Declared) lines() []line {
	var out []line
	for _, n := range d.Networks {
		out = append(out, n.lines()...)
	}
	for _, m := range d.Media {
		out = append(out, m.lines()...)
	}
	if d.Backup != nil {
		out = append(out, d.Backup.lines()...)
	}
	for _, h := range d.Hooks {
		out = append(out, line{text: h.words(), grants: true})
	}
	return out
}

// Words says everything declared in plain words, one thing a line.
func (d Declared) Words() []string {
	out := []string{}
	for _, s := range d.Slots {
		out = append(out, s.words())
	}
	for _, l := range d.lines() {
		out = append(out, l.text)
	}
	return out
}

// Missed are the declared things that have no effect on the device image there is.
func (d Declared) Missed() []string {
	out := []string{}
	for _, l := range d.lines() {
		if l.missed {
			out = append(out, l.text)
		}
	}
	return out
}

// Widens says what of next the owner has not agreed to with old.
func Widens(old, next Declared) []string {
	var out []string
	for _, s := range next.Slots {
		o, ok := old.Slot(s.Key)
		if !ok || o.Kind != s.Kind || o.Title != s.Title || o.PerProfile != s.PerProfile || more(s.Fields, o.Fields) || more(s.places(), o.places()) {
			out = append(out, lower(s.words()))
		}
	}
	before, after := old.lines(), next.lines()
	for _, l := range after {
		if l.grants && !hasLine(before, l.text) {
			out = append(out, lower(l.text))
		}
	}
	for _, l := range before {
		if l.limits && !hasLine(after, l.text) {
			out = append(out, "no longer holds: "+l.text)
		}
	}
	return out
}

func more(a, b []string) bool {
	return slices.ContainsFunc(a, func(x string) bool { return !slices.Contains(b, x) })
}

func hasLine(ls []line, text string) bool {
	return slices.ContainsFunc(ls, func(l line) bool { return l.text == text })
}

func lower(s string) string {
	for _, w := range []string{"Uses ", "The ", "Backups ", "Runs ", "That ", "Starts "} {
		if strings.HasPrefix(s, w) {
			return strings.ToLower(s[:1]) + s[1:]
		}
	}
	return s
}
