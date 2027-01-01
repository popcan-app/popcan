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
	// MaxSignIn is how many bytes all that Popcan does in an app takes together.
	MaxSignIn = 16 << 10
	// MaxRunArgs is how many words a program may be started with, itself among them.
	MaxRunArgs = 64
)

// SignInFault is what is wrong with what Popcan does in an app. Path begins with signin, settings, messages or mail, such as signin.round[1].path, or is secrets and the name of one.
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
	shellFlag   = regexp.MustCompile(`^-[a-zA-Z]*c$`)
	shellFlags  = regexp.MustCompile(`^-[a-zA-Z]*c[a-zA-Z]*$`)
	shells      = regexp.MustCompile(`(^|/)(ba|da|a|z|k)?sh$`)
	scriptFlag  = regexp.MustCompile(`^(-[a-zA-Z]*[eEpr]|--eval|--print|--run)$`)
	scripted    = regexp.MustCompile(`(^|/)(php|node|bun|perl|ruby|lua)[0-9.]*$`)
	stepMethods = []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
	sendMethods = []string{http.MethodPost, http.MethodPut, http.MethodPatch}

	// ownerWords are known in the session of the owner, roundWords in the new browser of a round, answerWords once Popcan
	// answered in it.
	ownerWords  = []string{"address", "lastaddress", "issuer", "client", "secret", "sub", "login", "password", "mail", "tz"}
	roundWords  = []string{"address", "lastaddress", "issuer", "client", "sub", "mail", "tz"}
	answerWords = []string{"back", "backpath", "query", "code", "state"}
	// linkWords are those of the person whose account is joined, whose password no step gets. personWords are those of
	// somebody new, beside the password of the owner.
	linkWords   = []string{"address", "lastaddress", "issuer", "client", "secret", "sub", "login", "mail", "tz"}
	personWords = slices.Concat(ownerWords, []string{"name", "ownerpassword"})
	// openWords may be seen by others on the machine, as the words a program is started with are.
	openWords = []string{"address", "lastaddress", "issuer", "client", "sub", "login", "mail", "tz", "name"}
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
	others   []string
	services []string
	steps    int
}

// space is what is known where a step stands. The words of the recipe are known to the pack alone, so in the owner's session
// any other word is taken for one of them.
type space struct {
	known   []string
	secrets []string
	owner   bool
	round   bool
	// sends is a Sending, which knows two words more.
	sends bool
}

// fields are the lines of a sign-in beside way and form, and whether it has them.
func (s OneSignIn) fields() (names []string, has map[string]bool) {
	return []string{"back", "fixed", "set", "own", "filled", "enable", "still", "renew", "link", "person", "round", "who", "after", "store", "cookies"}, map[string]bool{
		"back": len(s.Back) > 0, "form": s.Form != "", "fixed": s.Fixed, "set": len(s.Set) > 0, "own": s.Own != nil, "filled": s.Filled != nil,
		"enable": len(s.Enable) > 0, "still": s.Still != nil, "renew": len(s.Renew) > 0, "link": len(s.Link) > 0, "person": len(s.Person) > 0,
		"round": len(s.Round) > 0, "who": s.Who != nil, "after": len(s.After) > 0, "store": len(s.Store) > 0, "cookies": len(s.Cookies) > 0,
	}
}

// way wants what the way of a sign-in needs, and nothing that only the other one does.
func (r *signInRules) way(s OneSignIn) {
	names, has := s.fields()
	needs, never := []string{}, func(string) bool { return false }
	switch s.Way {
	case WayOIDC:
		needs, never = []string{"back", "form", "round", "who"}, func(name string) bool { return name == "person" }
		if has["enable"] {
			needs = append(needs, "still", "renew")
		}
	case WayAccounts:
		needs, never = []string{"person"}, func(name string) bool { return name != "person" }
	default:
		r.say("signin.way", BadValue, string(s.Way))
	}
	for _, name := range needs {
		if !has[name] {
			r.say("signin", Missing, name)
		}
	}
	for _, name := range names {
		if has[name] && never(name) {
			r.say("signin."+name, WrongForm, string(s.Way))
		}
	}
}

// place is where a text goes. Only what is sent to the app may carry a secret, and one of the file never in a path, which
// apps write into their logs. What a program is started with is kept by the engine, so no kept word goes there either.
type place int

const (
	shown place = iota
	inPath
	inArgs
	inside
)

func (r *signInRules) say(path string, code Code, detail string) {
	r.faults = append(r.faults, SignInFault{path, code, detail})
}

func (r *signInRules) all(p Plan) {
	if !p.SetsUp() {
		return
	}
	for _, s := range p.Secrets {
		switch {
		case s.Name == wordWho || slices.Contains(takenWords, s.Name) || p.Sends() && slices.Contains(sendingWords, s.Name):
			r.say("secrets."+s.Name, NameTaken, s.Name)
		case wordName.MatchString(s.Name):
			r.words = append(r.words, s.Name)
		default:
			r.others = append(r.others, s.Name)
		}
	}
	for _, s := range p.Services {
		r.services = append(r.services, s.Name)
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
	r.sendings(p, "messages", p.Messages)
	r.sendings(p, "mail", p.Mail)
	first := "mail"
	switch {
	case p.OneSignIn != nil:
		first = "signin"
	case len(p.Settings) > 0:
		first = "settings"
	case len(p.Messages) > 0:
		first = "messages"
	}
	if p.Web == nil {
		r.say(first, NoPage, "")
	}
	if r.steps > MaxSignInSteps {
		r.say(first, TooMuch, strconv.Itoa(MaxSignInSteps))
	}
	if b, err := json.Marshal([]any{p.OneSignIn, p.Settings, p.Messages, p.Mail}); err != nil || len(b) > MaxSignIn {
		r.say(first, TooMuch, strconv.Itoa(MaxSignIn))
	}
	if on := p.WithSignIn(true).WithWays(WayMessages, WayMail); slices.Contains(on.Given(), GivenScheme) && !p.HoldsAddress() {
		r.say(first, Missing, "PopcanAddress")
	}
}

func (r *signInRules) signIn(p Plan, s OneSignIn) {
	r.way(s)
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
	r.list("signin.link", s.Link, &space{known: slices.Clone(linkWords), secrets: r.words, owner: true})
	r.list("signin.person", s.Person, &space{known: slices.Clone(personWords), secrets: r.words, owner: true})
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
	if q.Path == "" {
		r.say("signin.who", WrongForm, "")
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
	r.page(p, at, s.At, s.With)
	owner := func() *space { return r.session(p) }
	r.one(at+".there", s.There, owner())
	r.list(at+".do", s.Do, owner())
	r.one(at+".check", s.Check, owner())
}

func (r *signInRules) page(p Plan, at, service string, with []string) {
	if service != "" && !p.hasPage(service) {
		code := UnknownService
		if _, ok := p.Service(service); ok {
			code = NoPage
		}
		r.say(at+".at", code, service)
	}
	for i, id := range with {
		if !p.isOn(id) {
			r.say(fmt.Sprintf("%s.with[%d]", at, i), UnknownPart, id)
		}
	}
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
	if q.Unless != nil {
		r.unless(at+".unless", *q.Unless, in, asks)
		q.Unless = nil
	}
	kinds := 0
	for _, is := range []bool{q.Merge == nil && (q.Method != "" || q.Path != ""), q.From != "", q.Popcan != "", q.Merge != nil, q.Run != nil} {
		if is {
			kinds++
		}
	}
	if kinds != 1 || asks && q.Path == "" && q.Run == nil || in.round && (q.Merge != nil || q.Run != nil) {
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
	case q.Merge != nil:
		if !equal(q, Step{Merge: q.Merge, Method: q.Method, Heads: q.Heads, Status: q.Status, Has: q.Has, Lacks: q.Lacks, Keep: q.Keep}) {
			r.say(at, WrongForm, "merge")
			return
		}
		r.merge(at+".merge", *q.Merge, in)
		r.sent(at, q, in, sendMethods)
		r.answer(at, q, in)
	case q.Run != nil:
		if !equal(q, Step{Run: q.Run, Has: q.Has, Lacks: q.Lacks, Keep: q.Keep}) {
			r.say(at, WrongForm, "run")
			return
		}
		r.run(at+".run", *q.Run, in)
		r.answer(at, q, in)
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
	r.sent(at, q, in, stepMethods)
	r.path(at+".path", q.Path, in)
	if q.Body != "" && q.Form != nil {
		r.say(at, WrongForm, "form")
	}
	r.text(at+".body", q.Body, in, inside)
	for _, key := range slices.Sorted(maps.Keys(q.Form)) {
		r.text(at+".form."+key, q.Form[key], in, inside)
	}
	r.answer(at, q, in)
}

// sent is what every request has.
func (r *signInRules) sent(at string, q Step, in *space, methods []string) {
	if !slices.Contains(methods, q.Method) {
		r.say(at, BadValue, "method")
	}
	if q.Status < 200 || q.Status > 599 {
		r.say(at, BadValue, "status")
	}
	for _, key := range slices.Sorted(maps.Keys(q.Heads)) {
		if !headForm.MatchString(key) {
			r.say(at+".heads."+key, BadName, key)
		}
		r.text(at+".heads."+key, q.Heads[key], in, inside)
	}
}

func (r *signInRules) path(at, path string, in *space) {
	rest, begins := strings.CutPrefix(path, backPath)
	begins = begins && slices.Contains(in.known, "backpath")
	if !begins && !strings.HasPrefix(path, "/") || strings.ContainsAny(wordForm.ReplaceAllString(rest, ""), " \t\r\n\\#") {
		r.say(at, BadValue, path)
	}
	r.text(at, path, in, inPath)
}

func (r *signInRules) answer(at string, q Step, in *space) {
	for name, all := range map[string][]string{"has": q.Has, "lacks": q.Lacks} {
		r.seen(at+"."+name, all, in)
	}
}

func (r *signInRules) seen(at string, all []string, in *space) {
	for i, x := range all {
		where := fmt.Sprintf("%s[%d]", at, i)
		if x == "" {
			r.say(where, BadValue, "")
		}
		r.text(where, x, in, shown)
	}
}

func (r *signInRules) merge(at string, m Merge, in *space) {
	r.path(at+".path", m.Path, in)
	if m.Put != "" {
		r.path(at+".put", m.Put, in)
	}
	if !IsObject(m.With) {
		r.say(at+".with", BadValue, "")
	}
	r.text(at+".with", m.With, in, inside)
	r.seen(at+".when", m.When, in)
}

func (r *signInRules) run(at string, x Run, in *space) {
	if !slices.Contains(r.services, x.Service) {
		r.say(at+".service", UnknownService, x.Service)
	}
	if x.User != "" && !ValidUser(x.User) {
		r.say(at+".user", BadName, x.User)
	}
	switch {
	case len(x.Args) == 0 || x.Args[0] == "":
		r.say(at, Missing, "args")
	case len(x.Args) > MaxRunArgs:
		r.say(at+".args", TooMuch, strconv.Itoa(MaxRunArgs))
	case secretForm.MatchString(x.Args[0]):
		r.say(at+".args[0]", BadValue, x.Args[0])
	}
	for i, a := range x.Args {
		where := fmt.Sprintf("%s.args[%d]", at, i)
		if i > 0 && isScript(x.Args[:i]) && wordForm.MatchString(a) {
			r.say(where, BadValue, a)
			continue
		}
		r.text(where, a, in, inArgs)
	}
	r.text(at+".input", x.Input, in, inside)
	for i, code := range x.Exit {
		if code < 0 || code > 255 {
			r.say(fmt.Sprintf("%s.exit[%d]", at, i), BadValue, strconv.Itoa(code))
		}
	}
}

// isScript says that what follows these words is read as a program, where the name of somebody could be a part of it. A pack
// gives such a name as a word behind the script.
func isScript(before []string) bool {
	last := len(before) - 1
	if shellFlag.MatchString(before[last]) || scriptFlag.MatchString(before[last]) && scripted.MatchString(before[0]) {
		return true
	}
	for ; last > 0 && strings.HasPrefix(before[last], "-"); last-- {
		if shellFlags.MatchString(before[last]) && slices.ContainsFunc(before[:last], shells.MatchString) {
			return true
		}
	}
	return false
}

// IsObject says that a text is a JSON object once its words are filled in.
func IsObject(text string) bool {
	var o map[string]any
	return json.Unmarshal([]byte(wordForm.ReplaceAllString(text, "x")), &o) == nil && o != nil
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
		case to == shown && slices.Contains(hiddenWords, m[1]), to != inside && own, to == inArgs && !slices.Contains(openWords, m[1]) && (!in.sends || !slices.Contains(sendingWords, m[1])):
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
	if !wordName.MatchString(name) || slices.Contains(takenWords, name) || slices.Contains(r.words, name) || in.sends && slices.Contains(sendingWords, name) || name == wordWho && at != "signin.who.keep."+wordWho {
		r.say(at, BadName, name)
		return
	}
	in.known = append(in.known, name)
}

func uses(q Step, word string) bool {
	b, err := json.Marshal(q)
	return err == nil && strings.Contains(string(b), "{"+word+"}")
}
