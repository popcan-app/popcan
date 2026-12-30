package serverapps

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

const (
	maxRecipeSteps = 8
	maxChangeSteps = 6
	maxRecipePath  = 300
	maxRecipeText  = 200
	maxRecipeMap   = 12
	maxRecipeSize  = 16 << 10
)

// Recipe is how Popcan signs the owner in to an app, written by an agent as data. It has no word for frames.
type Recipe struct {
	// First makes the owner's account, once.
	First []RecipeStep `json:"first,omitempty"`
	// Change replaces a password everybody knows, which is its word old, once.
	Change []RecipeStep `json:"change,omitempty"`
	Steps  []RecipeStep `json:"steps"`
	// Alive is asked with the session a browser has.
	Alive   *RecipeStep       `json:"alive,omitempty"`
	Store   map[string]string `json:"store,omitempty"`
	Cookies map[string]string `json:"cookies,omitempty"`
	// Login is the name of the account when the app wants a certain one.
	Login string `json:"login,omitempty"`
}

type RecipeStep struct {
	Method string            `json:"method"`
	Path   string            `json:"path"`
	Heads  map[string]string `json:"heads,omitempty"`
	JSON   map[string]any    `json:"json,omitempty"`
	Form   map[string]string `json:"form,omitempty"`
	Status int               `json:"status"`
	Has    []string          `json:"has,omitempty"`
	Keep   map[string]string `json:"keep,omitempty"`
}

type RecipePart string

const (
	PartFirst  RecipePart = "first"
	PartChange RecipePart = "change"
	PartSteps  RecipePart = "steps"
	PartAlive  RecipePart = "alive"
	PartEnd    RecipePart = "end"
)

// RecipeFault is why a recipe is refused before anything is sent.
type RecipeFault string

const (
	FaultSize     RecipeFault = "size"
	FaultMethod   RecipeFault = "method"
	FaultPath     RecipeFault = "path"
	FaultHead     RecipeFault = "head"
	FaultBody     RecipeFault = "body"
	FaultStatus   RecipeFault = "status"
	FaultWord     RecipeFault = "word"
	FaultKeep     RecipeFault = "keep"
	FaultPassword RecipeFault = "password"
	FaultLogin    RecipeFault = "login"
	FaultWrites   RecipeFault = "writes"
	FaultChange   RecipeFault = "change"
)

var faultWords = map[RecipeFault]string{
	FaultSize:     "too many steps or too much text",
	FaultMethod:   "the method is GET, POST, PUT or PATCH, and a GET has no body",
	FaultPath:     "the path begins with / and stays at the app; words may stand behind the ? alone, never the password",
	FaultHead:     "this header is not allowed, or its value is",
	FaultBody:     "send json or form, not both",
	FaultStatus:   "the status is 200 to 399",
	FaultWord:     "a word in braces is not known here",
	FaultKeep:     "keep needs a new name and an expression with one group",
	FaultPassword: "{password} is the whole value of a field with pass or pwd in its name, in one step that writes, or beside it in one named retype, repeat, again, confirm or verify, and stands nowhere else; such a field has no other value",
	FaultLogin:    "the step with {password} needs {login} too",
	FaultChange:   "in change one step sends {password}; a step that writes without it comes before, has no ? and sends only words in braces, numbers, true, false or nothing",
	FaultWrites:   "a step that writes without {password} comes before it in steps, has no ? and sends only words in braces, numbers, true, false or nothing",
}

// RecipeError names a step, counted from 1, and nothing of the app.
type RecipeError struct {
	Part  RecipePart
	Step  int
	Fault RecipeFault
}

func (e *RecipeError) Error() string {
	return fmt.Sprintf("serverapps: recipe refused, %s %d: %s", e.Part, e.Step, faultWords[e.Fault])
}

// RecipeCode is how a try ended.
type RecipeCode string

const (
	TriedWorked RecipeCode = "worked"
	// TriedStatus and TriedMissing name the step, the status and which of its has or keep was not there.
	TriedStatus  RecipeCode = "status"
	TriedMissing RecipeCode = "missing"
	TriedRefused RecipeCode = "refused"
	TriedSilent  RecipeCode = "silent"
	// TriedProves: a wrong password got in too.
	TriedProves RecipeCode = "proves-nothing"
	// TriedTells: an answer holds the password.
	TriedTells   RecipeCode = "tells"
	TriedUnknown RecipeCode = "no-guess"
	// TriedChecked: Popcan has a recipe of its own for this app.
	TriedChecked RecipeCode = "checked"
	TriedOften   RecipeCode = "often"
)

// RecipeTried is all an agent learns of a try. Missing are its own words or names, never the app's.
type RecipeTried struct {
	Code    RecipeCode `json:"code"`
	Part    RecipePart `json:"part,omitempty"`
	Step    int        `json:"step,omitempty"`
	Status  int        `json:"status,omitempty"`
	Missing string     `json:"missing,omitempty"`
	Guessed bool       `json:"guessed,omitempty"`
	// Owned says that Popcan knows an account of the owner in the app. Without one a recipe needs first.
	Owned bool      `json:"owned"`
	Frame FactState `json:"frame,omitempty"`
}

var (
	recipeWord   = regexp.MustCompile(`\{([A-Za-z0-9_-]*)\}`)
	recipeName   = regexp.MustCompile(`^[a-z][A-Za-z0-9]{0,31}$`)
	cookieName   = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+.^_|~-]+$`)
	recipeHeads  = []string{"accept", "authorization", "content-type", "x-requested-with"}
	recipeGiven  = []string{"login", "password", "address", "device", "now", "role"}
	recipeWrites = []string{http.MethodPost, http.MethodPut, http.MethodPatch}
)

// repeatField is where many apps want a new password once more. It holds one only beside a field that says so.
var repeatField = regexp.MustCompile(`(?i)^(re_?-?type|repeat|again|confirm|confirmation|verify)$`)

func secretField(name string) bool {
	name = strings.ToLower(name)
	return strings.Contains(name, "pass") || strings.Contains(name, "pwd")
}

// Check refuses what could carry the password anywhere but into the login of the app itself, or use the session of the owner
// for more than an opening.
func (r Recipe) Check() error {
	if b, err := json.Marshal(r); err != nil || len(b) > maxRecipeSize || len(r.Steps) == 0 || len(r.First)+len(r.Steps) > maxRecipeSteps || len(r.Login) > 64 || !plain(r.Login) || strings.ContainsAny(r.Login, "{}") || len(r.Store) > maxRecipeMap || len(r.Cookies) > maxRecipeMap || len(r.Change) > maxChangeSteps {
		return &RecipeError{PartEnd, 0, FaultSize}
	}
	if len(r.Change) > 0 {
		if err := checkChange(r.Change); err != nil {
			return err
		}
	}
	if len(r.First) > 0 {
		if _, err := checkSteps(PartFirst, r.First); err != nil {
			return err
		}
	}
	known, err := checkSteps(PartSteps, r.Steps)
	if err != nil {
		return err
	}
	if r.Alive != nil {
		if f := r.Alive.check(known); f != "" {
			return &RecipeError{PartAlive, 1, f}
		}
		if r.Alive.Method != http.MethodGet {
			return &RecipeError{PartAlive, 1, FaultMethod}
		}
		if len(r.Alive.Keep) > 0 {
			return &RecipeError{PartAlive, 1, FaultKeep}
		}
	}
	for name := range r.Cookies {
		if !cookieName.MatchString(name) {
			return &RecipeError{PartEnd, 0, FaultWord}
		}
	}
	for _, m := range []map[string]string{r.Store, r.Cookies} {
		for name, value := range m {
			if name == "" || len(name) > 128 || len(value) > maxRecipeText || !plain(name) || recipeWord.MatchString(name) || !words(value, known) {
				return &RecipeError{PartEnd, 0, FaultWord}
			}
		}
	}
	return nil
}

// checkChange lets a session with the known password do one thing: put the new one in its place.
func checkChange(steps []RecipeStep) error {
	known := append(slices.DeleteFunc(slices.Clone(recipeGiven), func(w string) bool { return w == "password" }), "old")
	sent := false
	for i, q := range steps {
		no := func(f RecipeFault) error { return &RecipeError{PartChange, i + 1, f} }
		if f := q.check(known); f != "" {
			return no(f)
		}
		values, _ := q.sends()
		carries := false
		for _, x := range values {
			secret := secretField(x.name) || repeatField.MatchString(x.name)
			is := x.value == "{password}" || x.value == "{old}"
			switch {
			case strings.Contains(x.value, "{old}") && x.value != "{old}", is && !secret:
				return no(FaultPassword)
			case secret && !is && x.text && x.value != "" && recipeWord.FindString(x.value) != x.value:
				return no(FaultPassword)
			}
			carries = carries || x.value == "{password}"
		}
		switch {
		case carries && sent:
			return no(FaultPassword)
		case !carries && q.Method != http.MethodGet && (sent || strings.Contains(q.Path, "?") || !q.bare()):
			return no(FaultChange)
		}
		sent = sent || carries
		for name := range q.Keep {
			if name == "old" {
				return no(FaultKeep)
			}
			known = append(known, name)
		}
	}
	if !sent {
		return &RecipeError{PartChange, len(steps), FaultPassword}
	}
	return nil
}

// checkSteps answers the words that are known after the steps, without the password.
func checkSteps(part RecipePart, steps []RecipeStep) ([]string, error) {
	known := slices.DeleteFunc(slices.Clone(recipeGiven), func(w string) bool { return w == "password" })
	sent := 0
	for i, q := range steps {
		no := func(f RecipeFault) ([]string, error) { return nil, &RecipeError{part, i + 1, f} }
		if f := q.check(known); f != "" {
			return no(f)
		}
		carries, clean := q.password()
		switch {
		case !clean:
			return no(FaultPassword)
		case carries && !q.login():
			return no(FaultLogin)
		case carries:
			if sent++; sent > 1 {
				return no(FaultPassword)
			}
		case q.Method != http.MethodGet && (part == PartSteps && sent > 0 || strings.Contains(q.Path, "?") || !q.bare()):
			return no(FaultWrites)
		}
		for name := range q.Keep {
			known = append(known, name)
		}
	}
	if sent == 0 {
		return nil, &RecipeError{part, len(steps), FaultPassword}
	}
	return known, nil
}

func (q RecipeStep) check(known []string) RecipeFault {
	writes := slices.Contains(recipeWrites, q.Method)
	switch {
	case !writes && (q.Method != http.MethodGet || q.JSON != nil || q.Form != nil):
		return FaultMethod
	case !pathOK(q.Path, known):
		return FaultPath
	case q.JSON != nil && q.Form != nil || len(q.JSON) > maxRecipeMap || len(q.Form) > maxRecipeMap:
		return FaultBody
	case q.Status < 200 || q.Status > 399:
		return FaultStatus
	case len(q.Has) > maxRecipeMap || len(q.Keep) > maxRecipeMap || len(q.Heads) > maxRecipeMap:
		return FaultSize
	}
	for name, value := range q.Heads {
		low := strings.ToLower(name)
		if !slices.Contains(recipeHeads, low) && !strings.Contains(low, "csrf") && !strings.Contains(low, "xsrf") || !plain(name) || !plain(value) || len(value) > maxRecipeText {
			return FaultHead
		}
		if strings.Contains(value, "{login}") || !words(value, known) {
			return FaultHead
		}
	}
	for _, has := range q.Has {
		if has == "" || len(has) > maxRecipeText || !words(has, []string{"login"}) {
			return FaultWord
		}
	}
	for name, is := range q.Keep {
		re, err := regexp.Compile(is)
		if err != nil || len(is) > maxRecipeText || re.NumSubexp() != 1 || !recipeName.MatchString(name) || slices.Contains(recipeGiven, name) {
			return FaultKeep
		}
	}
	sent, named := q.sends()
	for _, x := range sent {
		if x.value != "{password}" && strings.Contains(x.value, "{password}") {
			return FaultPassword
		}
		if x.value != "{password}" && !words(x.value, known) {
			return FaultWord
		}
	}
	if !named {
		return FaultWord
	}
	return ""
}

// sentValue is a value of a body with the name of the field it stands in.
type sentValue struct {
	name, value string
	text        bool
}

// sends is every value of the body; named is false when a name holds a word.
func (q RecipeStep) sends() (out []sentValue, named bool) {
	named = true
	var walk func(name string, v any)
	walk = func(name string, v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, x := range v {
				named = named && !recipeWord.MatchString(k)
				walk(k, x)
			}
		case []any:
			for _, x := range v {
				walk(name, x)
			}
		case string:
			out = append(out, sentValue{name, v, true})
		default:
			out = append(out, sentValue{name, fmt.Sprint(v), false})
		}
	}
	walk("", q.JSON)
	for k, v := range q.Form {
		named = named && !recipeWord.MatchString(k)
		out = append(out, sentValue{k, v, true})
	}
	return out, named
}

func (q RecipeStep) login() bool {
	sent, _ := q.sends()
	return strings.Contains(q.Path, "{login}") || slices.ContainsFunc(sent, func(x sentValue) bool { return strings.Contains(x.value, "{login}") })
}

// password says whether the step carries it, and whether every field for one holds that and nothing else.
func (q RecipeStep) password() (carries, clean bool) {
	clean = true
	sent, _ := q.sends()
	again := false
	for _, x := range sent {
		is := x.value == "{password}"
		if repeatField.MatchString(x.name) {
			again = again || is
			continue
		}
		carries = carries || is
		clean = clean && is == secretField(x.name)
	}
	return carries, clean && (carries || !again)
}

// bare: whatever the step sends is a word of Popcan or of the app, a number, a yes or no, or nothing.
func (q RecipeStep) bare() bool {
	sent, _ := q.sends()
	return !slices.ContainsFunc(sent, func(x sentValue) bool {
		return x.text && x.value != "" && recipeWord.FindString(x.value) != x.value
	})
}

func plain(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f })
}

func words(s string, known []string) bool {
	for _, m := range recipeWord.FindAllStringSubmatch(s, -1) {
		if !slices.Contains(known, m[1]) {
			return false
		}
	}
	return true
}

func pathOK(path string, known []string) bool {
	at, query, _ := strings.Cut(path, "?")
	if len(path) > maxRecipePath || !strings.HasPrefix(at, "/") || !plain(path) || strings.ContainsAny(path, "\\# ") || strings.ContainsAny(at, "{}") || !words(query, known) {
		return false
	}
	bare, err := url.PathUnescape(at)
	if err != nil || !plain(bare) || strings.Contains(bare, "//") || strings.ContainsAny(bare, "\\%?#") {
		return false
	}
	return !slices.ContainsFunc(strings.Split(bare, "/"), func(p string) bool { return p == "." || p == ".." })
}

// Enter is the recipe as the door runs it. frame is Popcan's own finding.
func (r Recipe) Enter(frame bool) (first []shelf.Request, e *shelf.Enter, err error) {
	if err := r.Check(); err != nil {
		return nil, nil, err
	}
	all := func(steps []RecipeStep) []shelf.Request {
		out := make([]shelf.Request, 0, len(steps))
		for _, q := range steps {
			out = append(out, q.request())
		}
		return out
	}
	e = &shelf.Enter{Login: r.Login, Steps: all(r.Steps), Store: r.Store, Cookies: r.Cookies, Frame: frame}
	if r.Alive != nil {
		e.Alive = new(r.Alive.request())
	}
	return all(r.First), e, nil
}

func (q RecipeStep) request() shelf.Request {
	out := shelf.Request{Method: q.Method, Path: q.Path, Heads: q.Heads, Form: q.Form, Status: q.Status, Has: q.Has, Keep: q.Keep}
	if q.JSON != nil {
		if b, err := json.Marshal(q.JSON); err == nil {
			out.Body = string(b)
		}
	}
	return out
}
