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

// SignInFault is what is wrong with the sign-in or the settings of a plan. Path is below x-popcan, such as signin.round[1].path.
type SignInFault struct {
	Path   string
	Code   Code
	Detail string
}

var (
	wordForm    = regexp.MustCompile(`\{([a-z][a-z0-9_]{0,30})\}`)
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
	// takenWords can be kept by no step.
	takenWords = slices.Concat(ownerWords, answerWords, []string{"name", "ownerpassword", "device", "now", "role"})
)

const (
	wordWho  = "who"
	backPath = "{backpath}"
)

// SignInFaults is empty for a sign-in and settings that keep all rules.
func (p Plan) SignInFaults() []SignInFault {
	r := signInRules{recipe: map[string]bool{}}
	r.all(p)
	return r.faults
}

// RecipeWords are the words the steps take from the sign-in the pack describes for the owner. It has to keep each of them.
func (p Plan) RecipeWords() []string {
	r := signInRules{recipe: map[string]bool{}}
	r.all(p)
	return slices.Sorted(maps.Keys(r.recipe))
}

type signInRules struct {
	faults []SignInFault
	recipe map[string]bool
	steps  int
}

// space is what is known where a step stands. The words of the recipe are known to the pack alone, so in the owner's session
// any other word is taken for one of them.
type space struct {
	known []string
	owner bool
}

func (r *signInRules) say(path string, code Code, detail string) {
	r.faults = append(r.faults, SignInFault{path, code, detail})
}

func (r *signInRules) all(p Plan) {
	if p.OneSignIn == nil && len(p.Settings) == 0 {
		return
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
		r.setting(at, s)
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
	owner := func() *space { return &space{known: slices.Clone(ownerWords), owner: true} }
	r.one("signin.own", s.Own, owner())
	r.one("signin.filled", s.Filled, owner())
	r.list("signin.enable", s.Enable, owner())
	r.one("signin.still", s.Still, owner())
	r.list("signin.renew", s.Renew, owner())
	round := &space{known: slices.Clone(roundWords)}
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
			r.text(at, m[key], round, false)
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

func (r *signInRules) setting(at string, s Setting) {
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
	if s.There == nil && slices.ContainsFunc(s.Do, func(q Step) bool { return q.Method == http.MethodPost }) {
		r.say(at, Missing, "there")
	}
	owner := func() *space { return &space{known: slices.Clone(ownerWords), owner: true} }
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
		if in.owner || m == nil || !equal(q, Step{Popcan: q.Popcan}) {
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
		if slices.Contains(hiddenWords, q.From) {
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
	r.text(at+".path", q.Path, in, true)
	r.text(at+".body", q.Body, in, true)
	for _, key := range slices.Sorted(maps.Keys(q.Heads)) {
		if !headForm.MatchString(key) {
			r.say(at+".heads."+key, BadName, key)
		}
		r.text(at+".heads."+key, q.Heads[key], in, true)
	}
	for _, key := range slices.Sorted(maps.Keys(q.Form)) {
		r.text(at+".form."+key, q.Form[key], in, true)
	}
	for name, all := range map[string][]string{"has": q.Has, "lacks": q.Lacks} {
		for i, x := range all {
			where := fmt.Sprintf("%s.%s[%d]", at, name, i)
			if x == "" {
				r.say(where, BadValue, "")
			}
			r.text(where, x, in, false)
		}
	}
}

// text holds each word of a text against the place it stands in. Only what is sent to the app may carry a secret.
func (r *signInRules) text(at, s string, in *space, sent bool) {
	for _, m := range wordForm.FindAllStringSubmatch(s, -1) {
		if !sent && slices.Contains(hiddenWords, m[1]) {
			r.say(at, SecretHere, m[1])
			continue
		}
		r.word(at, m[1], in)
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
	if !wordName.MatchString(name) || slices.Contains(takenWords, name) || name == wordWho && at != "signin.who.keep."+wordWho {
		r.say(at, BadName, name)
		return
	}
	in.known = append(in.known, name)
}

func uses(q Step, word string) bool {
	b, err := json.Marshal(q)
	return err == nil && strings.Contains(string(b), "{"+word+"}")
}
