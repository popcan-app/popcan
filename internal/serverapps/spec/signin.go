package spec

import (
	"net/http"
	"slices"
)

// WaySignIn is where an app asks Popcan who somebody is.
const WaySignIn = "signin"

type SignInWay string

const (
	// WayOIDC is an app that asks Popcan itself. WayAccounts is one where Popcan makes an account for each person.
	WayOIDC     SignInWay = "oidc"
	WayAccounts SignInWay = "accounts"
)

// OneSignIn is how everybody the owner lets in gets an account of their own in the app.
type OneSignIn struct {
	Way SignInWay `json:"way"`
	// Back are the paths of the app a sign-in may come back to. Form is where somebody signs in with a password.
	Back []string `json:"back,omitempty"`
	Form string   `json:"form,omitempty"`
	// Fixed says that the app knows one way back alone, that of its known address.
	Fixed bool `json:"fixed,omitempty"`
	// Set is what each service gets once Use says so. The names of the services are the keys.
	Set map[string][]Var `json:"set,omitempty"`
	// Own answers as described while another sign-in is on, Filled when one is filled in, on or off, and Still while the one of
	// Popcan is on.
	Own    *Step  `json:"own,omitempty"`
	Filled *Step  `json:"filled,omitempty"`
	Enable []Step `json:"enable,omitempty"`
	Still  *Step  `json:"still,omitempty"`
	Renew  []Step `json:"renew,omitempty"`
	// Link joins the account login with the person sub, for apps that do not do it at the first sign-in. Person makes the
	// account of somebody new where the way is WayAccounts.
	Link   []Step `json:"link,omitempty"`
	Person []Step `json:"person,omitempty"`
	// Round is one sign-in as a new browser, Who keeps the word who: the app's own id of whoever is signed in.
	Round   []Step            `json:"round,omitempty"`
	Who     *Step             `json:"who,omitempty"`
	After   []Step            `json:"after,omitempty"`
	Store   map[string]string `json:"store,omitempty"`
	Cookies map[string]string `json:"cookies,omitempty"`
	// Use is in no kept plan. WithSignIn sets it for the containers that are made now.
	Use bool `json:"use,omitempty"`
}

// Setting is something Popcan sets up in the app once. There answers as described when the owner has it already, Check once
// it is done.
type Setting struct {
	Name string `json:"name"`
	Says string `json:"says"`
	// At is the service whose page is asked, empty for the main one. With are parts that have to be on.
	At    string   `json:"at,omitempty"`
	With  []string `json:"with,omitempty"`
	There *Step    `json:"there,omitempty"`
	Do    []Step   `json:"do"`
	Check *Step    `json:"check"`
}

// Step is a request to the app, a word taken out of another (From), a question of the app that Popcan answers (Popcan), a
// change of a document of the app (Merge), or a program in one of its containers (Run).
type Step struct {
	Method string            `json:"method,omitempty"`
	Path   string            `json:"path,omitempty"`
	Heads  map[string]string `json:"heads,omitempty"`
	Body   string            `json:"body,omitempty"`
	Form   map[string]string `json:"form,omitempty"`
	Status int               `json:"status,omitempty"`
	Has    []string          `json:"has,omitempty"`
	Lacks  []string          `json:"lacks,omitempty"`
	// Keep takes the first group of each expression out of the answer, or out of the word From.
	Keep map[string]string `json:"keep,omitempty"`
	From string            `json:"from,omitempty"`
	// Leads is the word the head Location is kept as.
	Leads  string `json:"leads,omitempty"`
	Popcan string `json:"popcan,omitempty"`
	// Merge is sent with Method and Heads, and the rest of the step reads the last answer.
	Merge *Merge `json:"merge,omitempty"`
	// Run is read by Has, Lacks and Keep, which look at what the program printed.
	Run *Run `json:"run,omitempty"`
	// Unless is a question before the step, which is left out when the app answers as described. Only a Sending has one.
	Unless *Step `json:"unless,omitempty"`
}

// Merge reads a JSON document, lays With over it as RFC 7396 says and sends all of it back.
type Merge struct {
	Path string `json:"path"`
	// Put is where it is sent, Path when it is empty.
	Put  string `json:"put,omitempty"`
	With string `json:"with"`
	// When are texts of which the document has to have one, or it stays as it is.
	When []string `json:"when,omitempty"`
}

// Run is a program of the image of a service, without a shell.
type Run struct {
	Service string `json:"service"`
	// User is that of the service when it is empty.
	User string   `json:"user,omitempty"`
	Args []string `json:"args"`
	// Input alone may have secrets: the engine keeps Args.
	Input string `json:"input,omitempty"`
	// Exit are the codes of a program that did its work.
	Exit []int `json:"exit,omitempty"`
}

// WithDefaults fills in what a step may leave out: GET, or POST for a request that sends something and PUT for a document, the
// answer 200, and the code 0 of a program.
func (q Step) WithDefaults() Step {
	switch {
	case q.Merge != nil && q.Method == "":
		q.Method = http.MethodPut
	case q.Run != nil && len(q.Run.Exit) == 0:
		r := *q.Run
		r.Exit = []int{0}
		q.Run = &r
	}
	if q.Path == "" && q.Merge == nil {
		return q
	}
	if q.Method == "" {
		q.Method = http.MethodGet
		if q.Body != "" || q.Form != nil {
			q.Method = http.MethodPost
		}
	}
	if q.Status == 0 {
		q.Status = http.StatusOK
	}
	return q
}

// WithSignIn is the plan the containers are made from. The plan itself stays as it is.
func (p Plan) WithSignIn(on bool) Plan {
	if p.OneSignIn == nil {
		return p
	}
	if p.kept != nil {
		p = *p.kept
	}
	if was := p; on {
		p.kept = &was
	}
	s := *p.OneSignIn
	s.Use = on
	p.OneSignIn = &s
	if !on || len(s.Set) == 0 {
		return p
	}
	return p.setting(s.Set)
}

// setting is the plan with these variables where a service has none of the name.
func (p Plan) setting(set map[string][]Var) Plan {
	p.Services = slices.Clone(p.Services)
	for i := range p.Services {
		to := &p.Services[i]
		to.Env = slices.Clone(to.Env)
		for _, v := range set[to.Name] {
			if !to.sets(v.Name) {
				to.Env = append(to.Env, v)
			}
		}
	}
	return p
}

// SignInTaken says that the file or the owner gives one of the variables of the sign-in already.
func (p Plan) SignInTaken() bool {
	return p.OneSignIn != nil && p.taken(p.OneSignIn.Set)
}

func (p Plan) taken(set map[string][]Var) bool {
	for name, vars := range set {
		s, _ := p.Service(name)
		if slices.ContainsFunc(vars, func(v Var) bool { return s.sets(v.Name) }) {
			return true
		}
	}
	return false
}

// FollowsAddress says that something in the app has to change with its address: in its containers, or in its settings.
func (p Plan) FollowsAddress() bool {
	return p.HoldsAddress() || p.OneSignIn != nil && p.OneSignIn.Way == WayOIDC
}

func (s Service) sets(name string) bool {
	return slices.ContainsFunc(s.Env, func(v Var) bool { return v.Name == name })
}
