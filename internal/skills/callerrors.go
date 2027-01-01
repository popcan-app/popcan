package skills

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
)

// callError is an error of a host call in words that name the call. What the error is stays as it was.
type callError struct {
	text string
	err  error
}

func (e *callError) Error() string { return e.text }
func (e *callError) Unwrap() error { return e.err }

var (
	// callSignals end or hold a run; nobody reads them as a fault of the call.
	callSignals = []error{ErrWaiting, ErrStopped, ErrHandoff, ErrResumeEffect, context.Canceled, context.DeadlineExceeded}
	callKinds   = []error{scripthost.ErrScript, scripthost.ErrCapability, scripthost.ErrTooLarge, scripthost.ErrTimeout, scripthost.ErrNotFound, scripthost.ErrInvalid}
	innerCalls  = map[string]string{"devices.__enter": "devices.withApp", "devices.__leave": "devices.withApp", "devices.__atomic": "devices.atomic", "mcp.__read": "mcp.call", "mcp.__change": "mcp.call"}
)

// namedArgs are the arguments an error repeats, by position: what was asked for, never a text, a message or a value, which may be secret.
var namedArgs = map[string][]int{
	"devices.launch": {1}, "devices.stop": {0}, "devices.switchTo": {0}, "devices.withApp": {0}, "devices.open": {0}, "devices.key": {1}, "devices.shell": {0},
	"devices.tap": {0, 1, 2}, "devices.tree": {0}, "devices.screenshot": {0}, "devices.page": {0}, "devices.act": {1},
	"appdata.query": {0, 1}, "appdata.summary": {0}, "http.fetch": {0}, "traffic.replay": {1}, "traffic.json": {0},
	"db.exec": {0}, "db.query": {0}, "db.batch": {0}, "db.migrate": {0}, "db.table": {0, 1}, "db.from": {0}, "db.readFrom": {0},
	"kv.get": {0}, "kv.set": {0}, "kv.delete": {0}, "widgets.define": {0}, "widgets.update": {0}, "widgets.remove": {0},
	"storage.read": {0}, "storage.write": {0}, "storage.remove": {0}, "storage.stat": {0}, "storage.list": {0},
	"files.list": {0}, "files.read": {0}, "files.stat": {0}, "files.move": {0, 1}, "files.rename": {0, 1}, "files.remove": {0}, "files.send": {0}, "files.toStorage": {0, 1},
	"artifacts.save": {0}, "artifacts.json": {0}, "artifacts.text": {0}, "artifacts.screenshot": {0}, "wallet.remove": {0}, "wallet.offers": {0}, "wallet.list": {0},
	"mcp.call": {0, 1}, "mail.read": {0}, "calls.transcript": {0}, "settings.get": {0},
}

// missing says what a bare "not found" of a call means and where to look.
var missing = map[string]string{
	"devices.launch":     "the phone has no such app or display; devices.apps() lists the apps and devices.status() the displays",
	"devices.stop":       "the phone has no such app; devices.apps() lists them",
	"devices.switchTo":   "the phone has no such app; devices.apps() lists them",
	"devices.withApp":    "the phone has no such app; devices.apps() lists them",
	"devices.open":       "the phone has no app that opens this",
	"devices.act":        "no such node is on the screen; devices.tree() shows what is there",
	"devices.page":       "no web page is open on this display; devices.open shows one",
	"appdata.query":      "no such app or database; appdata.summary lists the databases of an app",
	"appdata.summary":    "the phone has no such app, or it keeps no databases",
	"widgets.update":     "the skill has no such widget; widgets.define makes one and widgets.list names them",
	"widgets.remove":     "the skill has no such widget; widgets.list names them",
	"wallet.remove":      "the skill has no such item; wallet.list names them",
	"wallet.offers":      "the skill has no such card; wallet.upsert makes it",
	"wallet.upsert":      "the skill has no such parent item; write the parent first",
	"mail.read":          "no such mail; mail.search finds them",
	"mail.reply":         "no such mail; mail.search finds them",
	"calls.transcript":   "no such call, or it has no transcript; calls.list names them",
	"files.list":         "no such folder; files.list of the folder above shows what is there",
	"devices.screenshot": "the phone has no such display; devices.status() lists them",
	"devices.tree":       "the phone has no such display; devices.status() lists them",
}

// testSources are the fixtures a module answers from in tests.
var testSources = map[string]string{
	"files": "fixtures/files.json", "mail": "fixtures/mail.json", "sms": "fixtures/sms.json", "calls": "fixtures/calls.json", "codes": "fixtures/codes.json",
	"ai": "fixtures/ai.json", "calendar": "fixtures/calendar.json", "hooks": "fixtures/hooks.json", "task": "fixtures/snapshots.json", "settings": SettingsFile,
}

// nameCalls makes every error a script gets say which call failed, with what, why, and where it can what would mend it.
func nameCalls(mods map[string]scripthost.Module, test bool) map[string]scripthost.Module {
	out := make(map[string]scripthost.Module, len(mods))
	for module, m := range mods {
		if m == nil {
			continue
		}
		with := make(scripthost.Module, len(m))
		for name, f := range m {
			if call := f.Call; call != nil {
				f.Call = func(ctx context.Context, a []any) (any, error) {
					v, err := call(ctx, a)
					if err != nil {
						err = nameCall(module, name, a, err, test)
					}
					return v, err
				}
			}
			with[name] = f
		}
		out[module] = with
	}
	return out
}

func named(err error) bool {
	if _, done := errors.AsType[*callError](err); done {
		return true
	}
	told := errors.Is(err, scripthost.ErrScript)
	return slices.ContainsFunc(callSignals, func(k error) bool {
		return errors.Is(err, k) && (!told || k != context.Canceled && k != context.DeadlineExceeded) //nolint:errorlint // the very values of the list
	})
}

// kindAndWords cut an error into the text of its kind, which stays in front, and what it says.
func kindAndWords(err error) (head, words string) {
	words = errtext.Of(err)
	for _, k := range callKinds {
		if !errors.Is(err, k) {
			continue
		}
		kind := errtext.Of(k)
		if rest, ok := strings.CutPrefix(words, kind+": "); ok {
			words = rest
		} else if words == kind {
			words = "it failed without saying why"
		}
		return k.Error() + ": ", words
	}
	return "", words
}

// nameCheck is nameCall for a checkpoint. One that does not hold names itself.
func nameCheck(cp scripthost.Checkpoint, err error) error {
	if err == nil || errors.Is(err, scripthost.ErrCheckpoint) || named(err) {
		return err
	}
	head, words := kindAndWords(err)
	if words == "bad arguments" {
		words += "; ui needs one of text, desc, id, resource, class, role, name and package, page needs text, shape needs flow"
	}
	return &callError{text: fmt.Sprintf("%scheckpoint %q: %s", head, cp.Name, words), err: err}
}

func nameCall(module, name string, a []any, err error, test bool) error {
	if named(err) {
		return err
	}
	full := module + "." + name
	if outer, ok := innerCalls[full]; ok {
		full = outer
		_, name, _ = strings.Cut(outer, ".")
	}
	head, words := kindAndWords(err)
	words = explain(module, full, name, words, test)
	if !strings.Contains(words, full) {
		if args := shownArgs(full, a, words); args != "" {
			words = full + " " + args + ": " + words
		} else {
			words = full + ": " + words
		}
	}
	return &callError{text: head + words, err: err}
}

func explain(module, full, name, words string, test bool) string {
	switch words {
	case "not found", "message not found", "no such file", "there is no such file or folder":
		out := words
		if more, ok := missing[full]; ok {
			out = more
		} else if words == "not found" {
			out = "there is no such thing"
		}
		if from, ok := testSources[module]; ok && test {
			out += "; in tests it comes from " + from
		}
		return out
	case "bad arguments", "invalid request", "invalid":
		if sig := signatureOf(module, name); sig != "" {
			return "bad arguments; it takes " + sig
		}
		return "bad arguments; skills_types has its form"
	case "unavailable":
		switch {
		case test && module == "appdata":
			return "unavailable: tests have no databases of apps; give the rows to a function of their own and test that"
		case test:
			return "unavailable in tests"
		case module == "devices" || module == "appdata" || module == "files" || module == "traffic":
			return "unavailable: the phone is off or does not answer; the same call may work later"
		}
		return "unavailable on this server now"
	case "operation unsupported":
		if test {
			return "operation unsupported: the fake phone of tests cannot do it"
		}
		return "operation unsupported: this phone cannot do it"
	case "denied by policy":
		return "denied by policy: the owner's settings do not allow it"
	case "limit exceeded":
		return "limit exceeded: what was asked for, or its answer, is too large"
	}
	if module == "db" && strings.Contains(words, "no such table: ") {
		words += "; make it first with db.table or db.migrate"
		if test {
			words += ", a test file starts with empty databases"
		}
	}
	return strings.TrimPrefix(words, "not found: ")
}

func shownArgs(full string, a []any, words string) string {
	var out []string
	for _, i := range namedArgs[full] {
		switch v := argAt(a, i).(type) {
		case string:
			switch {
			case full == "http.fetch", full == "devices.open":
				v = safeURL(v)
			case moduleOf(full) == "db" && !plainName.MatchString(v), full == "devices.key" && strings.ContainsAny(v, "0123456789"):
				continue
			}
			if v = textcap.Line(v, 200); v != "" && !strings.Contains(words, v) {
				out = append(out, strconv.Quote(v))
			}
		case float64:
			out = append(out, strconv.FormatFloat(v, 'f', -1, 64))
		case map[string]any:
			var sel agenttools.Selector
			if full == "devices.act" && into(a, i, &sel) == nil && !strings.Contains(words, "no node with ") {
				for _, said := range []*string{&sel.Text, &sel.Desc, &sel.Name} {
					*said = codeLike.ReplaceAllString(*said, "(digits)")
				}
				out = append(out, sel.String())
			}
			if p, ok := v["path"].(string); ok && full == "traffic.replay" && !strings.Contains(words, p) {
				out = append(out, strconv.Quote(textcap.Line(safeURL(p), 200)))
			}
		}
	}
	return strings.Join(out, ", ")
}

var (
	plainName = regexp.MustCompile(`^[\w./-]{1,100}$`)
	codeLike  = regexp.MustCompile(`\d(?:[ -]?\d){3,}`)
	longToken = regexp.MustCompile(`^[\w=.~:-]{20,}$`)
)

func moduleOf(full string) string {
	name, _, _ := strings.Cut(full, ".")
	return name
}

// safeURL is an address without what may open something: who signs in, credentials and codes of its query, long tokens of its path.
func safeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "an address that does not parse"
	}
	if u.Opaque != "" {
		return u.Scheme + ":..."
	}
	u.User, u.Fragment, u.RawFragment = nil, "", ""
	segs := strings.Split(u.Path, "/")
	for i, s := range segs {
		if longToken.MatchString(s) && strings.ContainsAny(s, "0123456789") {
			segs[i] = "redacted"
		}
	}
	u.Path, u.RawPath = strings.Join(segs, "/"), ""
	q := u.Query()
	for k, vs := range q {
		for i, v := range vs {
			if strings.EqualFold(k, "code") || longToken.MatchString(v) && strings.ContainsAny(v, "0123456789") {
				vs[i] = "redacted"
			}
		}
	}
	u.RawQuery = q.Encode()
	return sketch.MaskURL(u.String())
}

const maxSignature = 300

var signatures = sync.OnceValue(func() map[string]string {
	member := regexp.MustCompile(`^    ([A-Za-z_$][\w$]*)[(<].*`)
	out := map[string]string{}
	for _, b := range declBlocks() {
		if b.module != "popcan" || b.kind != "const" {
			continue
		}
		for line := range strings.SplitSeq(b.text, "\n") {
			if m := member.FindStringSubmatch(line); m != nil {
				if k := b.name + "." + m[1]; out[k] == "" {
					out[k] = textcap.Line(strings.TrimSpace(line), maxSignature)
				}
			}
		}
	}
	return out
})

func signatureOf(module, name string) string { return signatures()[module+"."+name] }
