package spec

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	MaxSignInSteps = 40
	MaxSettings    = 12
	MaxSettingSays = 200
	// MaxSignIn is how many bytes the sign-in and the settings of a plan take together.
	MaxSignIn = 16 << 10
)

// SignInFault is what is wrong with the sign-in or the settings of a plan. Path begins with
// signin or settings, such as signin.round[1].path, or is secrets and the name of one.
type SignInFault struct {
	Path   string
	Code   Code
	Detail string
}

var (
	wordForm    = regexp.MustCompile(`\{([a-z][a-z0-9_]{0,30})\}`)
	secretForm  = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]{0,63})\}`)
	wordName    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,30}$`)
	onlyWord    = regexp.MustCompile(`^\{([a-z][a-z0-9_]{0,30})\}$`)
	settingForm = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)
	pathForm    = regexp.MustCompile(`^/[^\s\\{}#]{0,300}$`)
	headForm    = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]{1,100}$")
	stepMethods = []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

	// ownerWords are known in the session of the owner, roundWords in the new browser of a round, answerWords once Popcan
	// answered in it.
	ownerWords  = []string{"address", "lastaddress", "issuer", "client", "secret", "sub", "login", "password", "mail", "tz"}
	roundWords  = []string{"address", "lastaddress", "issuer", "client", "sub", "mail", "tz"}
	answerWords = []string{"back", "backpath", "query", "code", "state"}
	// hiddenWords stand only in what is sent to the app.
	hiddenWords = []string{"password", "ownerpassword", "secret"}
	// bareWords are known in an app without accounts.
	bareWords = []string{"address", "lastaddress", "tz"}
	// takenWords can be kept by no step.
	takenWords = slices.Concat(ownerWords, answerWords, []string{"name", "ownerpassword", "device", "now", "role"})
)

const (
	wordWho  = "who"
	backPath = "{backpath}"
)

// SignInFaults is empty for a sign-in and settings that keep all rules.
func (p Plan) SignInFaults() []SignInFault {
	return rulesOf(p).faults
}

// RecipeWords are the words the steps take from the sign-in the pack describes for the owner. It has to keep each of them.
func (p Plan) RecipeWords() []string {
	return slices.Sorted(maps.Keys(rulesOf(p).recipe))
}

// BareWords are the words of an app without accounts, beside its secrets.
func BareWords() []string { return slices.Clone(bareWords) }

// IsWord says that a secret of this name can be a word of the steps.
func IsWord(name string) bool { return wordName.MatchString(name) }

// SecretWords are the secrets of the file whose values the steps send. No report, log or error may show one.
func (p Plan) SecretWords() []string {
	return slices.Sorted(maps.Keys(rulesOf(p).secrets))
}

func rulesOf(p Plan) signInRules {
	r := signInRules{recipe: map[string]bool{}, secrets: map[string]bool{}}
	r.all(p)
	return r
}

type signInRules struct {
	faults []SignInFault
	recipe map[string]bool
	// secrets are those the steps use, words all that they may.
	secrets map[string]bool
	words   []string
	// others are secrets whose names are no words.
	others []string
	steps  int
}

// space is what is known where a step stands. The words of the recipe are known to the pack alone, so in the owner's session
// any other word is taken for one of them.
type space struct {
	known   []string
	secrets []string
	owner   bool
	round   bool
}

// place is where a text goes. Only what is sent to the app may carry a secret, and one of the file never in a path, which
// apps write into their logs.
type place int

const (
	shown place = iota
	inPath
	inside
)

func (r *signInRules) say(path string, code Code, detail string) {
	r.faults = append(r.faults, SignInFault{path, code, detail})
}

func (r *signInRules) all(p Plan) {
	if p.OneSignIn == nil && len(p.Settings) == 0 {
		return
	}
	for _, s := range p.Secrets {
		switch {
		case s.Name == wordWho || slices.Contains(takenWords, s.Name):
			r.say("secrets."+s.Name, NameTaken, s.Name)
		case wordName.MatchString(s.Name):
			r.words = append(r.words, s.Name)
		default:
			r.others = append(r.others, s.Name)
		}
	}
	if p.OneSignIn != nil {
		r.signIn(p, *p.OneSignIn)
	}
	if len(p.Settings) > MaxSettings {
		r.say("settings", TooMuch, strconv.Itoa(MaxSettings))
	}
	for i, s := range p.Settings {
		at := fmt.Sprintf("settings[%d]", i)
		if slices.ContainsFunc(p.Settings[:i], func(o Setting) bool { return o.Name == s.Name }) {
			r.say(at+".name", NameTaken, s.Name)
		}
		r.setting(p, at, s)
	}
	first := "signin"
	if p.OneSignIn == nil {
		first = "settings"
	}
	if p.Web == nil {
		r.say(first, NoPage, "")
	}
	if r.steps > MaxSignInSteps {
		r.say(first, TooMuch, strconv.Itoa(MaxSignInSteps))
	}
	if b, err := json.Marshal([]any{p.OneSignIn, p.Settings}); err != nil || len(b) > MaxSignIn {
		r.say(first, TooMuch, strconv.Itoa(MaxSignIn))
	}
	if on := p.WithSignIn(true); slices.Contains(on.Given(), GivenScheme) && !p.HoldsAddress() {
		r.say(first, Missing, "PopcanAddress")
	}
}

func (r *signInRules) signIn(p Plan, s OneSignIn) {
	if s.Way != WayOIDC {
		r.say("signin.way", BadValue, string(s.Way))
	}
	for _, x := range []struct {
		name  string
		there bool
	}{
		{"back", len(s.Back) > 0},
		{"form", s.Form != ""},
		{"round", len(s.Round) > 0},
		{"who", s.Who != nil},
		{"still", s.Still != nil || len(s.Enable) == 0},
		{"renew", len(s.Renew) > 0 || len(s.Enable) == 0},
	} {
		if !x.there {
			r.say("signin", Missing, x.name)
		}
	}
	for i, b := range s.Back {
		if !pathForm.MatchString(b) || strings.Contains(b, "?") {
			r.say(fmt.Sprintf("signin.back[%d]", i), BadValue, b)
		}
	}
	if s.Form != "" && !pathForm.MatchString(s.Form) {
		r.say("signin.form", BadValue, s.Form)
	}
	for name := range s.Set {
		if _, ok := p.Service(name); !ok {
			r.say("signin.set."+name, UnknownService, name)
		}
	}
	owner := func() *space { return r.session(p) }
	r.one("signin.own", s.Own, owner())
	r.one("signin.filled", s.Filled, owner())
	r.list("signin.enable", s.Enable, owner())
	r.one("signin.still", s.Still, owner())
	r.list("signin.renew", s.Renew, owner())
	round := &space{known: slices.Clone(roundWords), round: true}
	r.list("signin.round", s.Round, round)
	answers := 0
	for _, q := range s.Round {
		if q.Popcan != "" {
			answers++
		}
	}
	if len(s.Round) > 0 && answers != 1 {
		r.say("signin.round", BadValue, "popcan")
	}
	r.who(s.Who, round)
	r.list("signin.after", s.After, owner())
	for name, m := range map[string]map[string]string{"store": s.Store, "cookies": s.Cookies} {
		for _, key := range slices.Sorted(maps.Keys(m)) {
			at := "signin." + name + "." + key
			if key == "" || name == "cookies" && !headForm.MatchString(key) {
				r.say(at, BadName, key)
			}
			r.text(at, m[key], round, shown)
		}
	}
}

// who is asked in the session of the recipe and in that of a round, so both have to know its words.
func (r *signInRules) who(q *Step, round *space) {
	if q == nil {
		return
	}
	if len(q.Keep) != 1 || q.Keep[wordWho] == "" {
		r.say("signin.who.keep", Missing, wordWho)
		return
	}
	both := &space{}
	for _, w := range round.known {
		if slices.Contains(answerWords, w) {
			continue
		}
		both.known = append(both.known, w)
		if !slices.Contains(ownerWords, w) && uses(*q, w) {
			r.recipe[w] = true
		}
	}
	r.step("signin.who", *q, both, true)
}

// session is what is known where Popcan asks as the owner, or as nobody in an app without accounts.
func (r *signInRules) session(p Plan) *space {
	if p.First == FirstNone {
		return &space{known: slices.Clone(bareWords), secrets: r.words}
	}
	return &space{known: slices.Clone(ownerWords), secrets: r.words, owner: true}
}

func (r *signInRules) setting(p Plan, at string, s Setting) {
	if !settingForm.MatchString(s.Name) {
		r.say(at+".name", BadName, s.Name)
	}
	if s.Says == "" {
		r.say(at, Missing, "says")
	} else if utf8.RuneCountInString(s.Says) > MaxSettingSays || wordForm.MatchString(s.Says) {
		r.say(at+".says", BadValue, s.Says)
	}
	if len(s.Do) == 0 {
		r.say(at, Missing, "do")
	}
	if s.Check == nil {
		r.say(at, Missing, "check")
	}
	if s.At != "" && !p.hasPage(s.At) {
		code := UnknownService
		if _, ok := p.Service(s.At); ok {
			code = NoPage
		}
		r.say(at+".at", code, s.At)
	}
	for i, id := range s.With {
		if !p.isOn(id) {
			r.say(fmt.Sprintf("%s.with[%d]", at, i), UnknownPart, id)
		}
	}
	owner := func() *space { return r.session(p) }
	r.one(at+".there", s.There, owner())
	r.list(at+".do", s.Do, owner())
	r.one(at+".check", s.Check, owner())
}

func (r *signInRules) one(at string, q *Step, in *space) {
	if q != nil {
		r.step(at, *q, in, true)
	}
}

func (r *signInRules) list(at string, all []Step, in *space) {
	for i, q := range all {
		r.step(fmt.Sprintf("%s[%d]", at, i), q, in, false)
	}
}

func (r *signInRules) step(at string, q Step, in *space, asks bool) {
	r.steps++
	kinds := 0
	for _, is := range []bool{q.Method != "" || q.Path != "", q.From != "", q.Popcan != ""} {
		if is {
			kinds++
		}
	}
	if kinds != 1 || asks && q.Path == "" {
		r.say(at, WrongForm, "")
		return
	}
	switch {
	case q.Popcan != "":
		m := onlyWord.FindStringSubmatch(q.Popcan)
		if !in.round || m == nil || !equal(q, Step{Popcan: q.Popcan}) {
			r.say(at+".popcan", BadValue, q.Popcan)
			return
		}
		r.word(at+".popcan", m[1], in)
		in.known = append(in.known, answerWords...)
		return
	case q.From != "":
		if len(q.Keep) == 0 || !equal(q, Step{From: q.From, Keep: q.Keep}) {
			r.say(at, WrongForm, "from")
			return
		}
		if slices.Contains(hiddenWords, q.From) || slices.Contains(in.secrets, q.From) {
			r.say(at+".from", SecretHere, q.From)
		} else {
			r.word(at+".from", q.From, in)
		}
	default:
		r.request(at, q, in)
	}
	for _, name := range slices.Sorted(maps.Keys(q.Keep)) {
		re, err := regexp.Compile(q.Keep[name])
		if err != nil || re.NumSubexp() < 1 {
			r.say(at+".keep."+name, BadValue, q.Keep[name])
		}
		r.keeps(at+".keep."+name, name, in)
	}
	if q.Leads != "" {
		r.keeps(at+".leads", q.Leads, in)
	}
}

func (r *signInRules) request(at string, q Step, in *space) {
	if !slices.Contains(stepMethods, q.Method) {
		r.say(at, BadValue, "method")
	}
	if q.Status < 200 || q.Status > 599 {
		r.say(at, BadValue, "status")
	}
	rest, begins := strings.CutPrefix(q.Path, backPath)
	begins = begins && slices.Contains(in.known, "backpath")
	if !begins && !strings.HasPrefix(q.Path, "/") || strings.ContainsAny(wordForm.ReplaceAllString(rest, ""), " \t\r\n\\#") {
		r.say(at+".path", BadValue, q.Path)
	}
	if q.Body != "" && q.Form != nil {
		r.say(at, WrongForm, "form")
	}
	r.text(at+".path", q.Path, in, inPath)
	r.text(at+".body", q.Body, in, inside)
	for _, key := range slices.Sorted(maps.Keys(q.Heads)) {
		if !headForm.MatchString(key) {
			r.say(at+".heads."+key, BadName, key)
		}
		r.text(at+".heads."+key, q.Heads[key], in, inside)
	}
	for _, key := range slices.Sorted(maps.Keys(q.Form)) {
		r.text(at+".form."+key, q.Form[key], in, inside)
	}
	for name, all := range map[string][]string{"has": q.Has, "lacks": q.Lacks} {
		for i, x := range all {
			where := fmt.Sprintf("%s.%s[%d]", at, name, i)
			if x == "" {
				r.say(where, BadValue, "")
			}
			r.text(where, x, in, shown)
		}
	}
}

// text holds each word of a text against the place it stands in.
func (r *signInRules) text(at, s string, in *space, to place) {
	for _, m := range secretForm.FindAllStringSubmatch(s, -1) {
		if slices.Contains(r.others, m[1]) {
			r.say(at, BadName, m[1])
		}
	}
	for _, m := range wordForm.FindAllStringSubmatch(s, -1) {
		own := slices.Contains(in.secrets, m[1])
		switch {
		case to == shown && slices.Contains(hiddenWords, m[1]), to != inside && own:
			r.say(at, SecretHere, m[1])
		case own:
			r.secrets[m[1]] = true
		default:
			r.word(at, m[1], in)
		}
	}
}

func (r *signInRules) word(at, name string, in *space) {
	switch {
	case slices.Contains(in.known, name):
	case in.owner && wordName.MatchString(name) && !slices.Contains(takenWords, name) && name != wordWho:
		r.recipe[name] = true
	default:
		r.say(at, UnknownVariable, name)
	}
}

func (r *signInRules) keeps(at, name string, in *space) {
	if !wordName.MatchString(name) || slices.Contains(takenWords, name) || slices.Contains(r.words, name) || name == wordWho && at != "signin.who.keep."+wordWho {
		r.say(at, BadName, name)
		return
	}
	in.known = append(in.known, name)
}

func uses(q Step, word string) bool {
	b, err := json.Marshal(q)
	return err == nil && strings.Contains(string(b), "{"+word+"}")
}
