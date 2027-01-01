package spec

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
)

// MaxSendings is how many pages of one app are told to write to Popcan.
const MaxSendings = 6

// WayMessages and WayMail are where an app writes messages and mail to. Neither is a way of a kept plan, so neither holds an
// app in its place.
const (
	WayMessages = "messages"
	WayMail     = "mail"

	MessagesPort = 9002
	MailPort     = 9003
)

// What the services of an app get as the mail server.
const (
	GivenMailHost = "PopcanMailHost"
	GivenMailPort = "PopcanMailPort"
	GivenMailFrom = "PopcanMailFrom"
)

// Words of the steps of a Sending beside those of a Setting: where messages go, with the port, and the owner's address.
const (
	WordMessages  = "messages"
	WordOwnerMail = "ownermail"
)

// MessagesAt is what WordMessages stands for.
func MessagesAt() string { return PopcanHost + ":" + strconv.Itoa(MessagesPort) }

var sendingWords = []string{WordMessages, WordOwnerMail}

// GivenMail is what an app gets as the mail server.
func GivenMail(app string) map[string]string {
	return map[string]string{GivenMailHost: PopcanHost, GivenMailPort: strconv.Itoa(MailPort), GivenMailFrom: app + "@" + PopcanHost}
}

// Sending is how Popcan has one page of an app write to it. The blocks messages and mail of setup.yaml are each one Sending or
// a list of them, for an app of several programs. heads stand for all steps of one, as in a Setting. Where something in Set
// is taken, or There answers as described, the owner set it up and nothing is touched.
type Sending struct {
	// At is the service whose page is asked, empty for the main one. With are parts that have to be on.
	At   string           `json:"at,omitempty"`
	With []string         `json:"with,omitempty"`
	Set  map[string][]Var `json:"set,omitempty"`

	There *Step  `json:"there,omitempty"`
	Do    []Step `json:"do,omitempty"`
	// Check is asked after Do and before every Try, which knows the words it keeps.
	Check *Step `json:"check,omitempty"`
	// Try has the app send a test. Without it the first one that comes is the proof.
	Try *Step `json:"try,omitempty"`
}

// Steps are all a Sending asks or changes in the app.
func (s Sending) Steps() (out []Step) {
	out = addSteps(nil, s.There)
	for _, q := range s.Do {
		out = append(addSteps(out, q.Unless), q)
	}
	return addSteps(out, s.Check, s.Try)
}

// Sendings are those of a way.
func (p Plan) Sendings(way string) []Sending {
	switch way {
	case WayMessages:
		return p.Messages
	case WayMail:
		return p.Mail
	}
	return nil
}

// SetsUp says that there is something Popcan does in the app once it runs.
func (p Plan) SetsUp() bool {
	return p.OneSignIn != nil || len(p.Settings) > 0 || p.Sends()
}

func (p Plan) Sends() bool { return len(p.Messages) > 0 || len(p.Mail) > 0 }

// SendingTaken says that the file or the owner gives one of its variables already.
func (p Plan) SendingTaken(s Sending) bool {
	if p.kept != nil {
		p = *p.kept
	}
	return p.taken(s.Set)
}

// WithWays is the plan the containers are made from, with these ways to Popcan open. The plan itself stays as it is.
func (p Plan) WithWays(open ...string) Plan {
	if len(open) == 0 {
		return p
	}
	if p.kept == nil {
		was := p
		p.kept = &was
	}
	p.Opens = slices.Sorted(slices.Values(open))
	for _, way := range p.Opens {
		for _, s := range p.Sendings(way) {
			if !p.SendingTaken(s) {
				p = p.setting(s.Set)
			}
		}
	}
	return p
}

func (r *signInRules) sendings(p Plan, block string, all []Sending) {
	if len(all) > MaxSendings {
		r.say(block, TooMuch, strconv.Itoa(MaxSendings))
	}
	for i, s := range all {
		at := fmt.Sprintf("%s[%d]", block, i)
		r.page(p, at, s.At, s.With)
		for _, name := range slices.Sorted(maps.Keys(s.Set)) {
			if _, ok := p.Service(name); !ok {
				r.say(at+".set."+name, UnknownService, name)
			}
		}
		if len(s.Do) == 0 && len(s.Set) == 0 {
			r.say(at, Missing, "do")
		}
		if len(s.Do) > 0 && s.Check == nil {
			r.say(at, Missing, "check")
		}
		in := func() *space {
			x := r.session(p)
			x.known, x.sends = append(x.known, sendingWords...), true
			return x
		}
		r.one(at+".there", s.There, in())
		r.list(at+".do", s.Do, in())
		tries := in()
		r.one(at+".check", s.Check, tries)
		r.one(at+".try", s.Try, tries)
	}
}

func (r *signInRules) unless(at string, q Step, in *space, asks bool) {
	if !in.sends || asks {
		r.say(at, WrongForm, "unless")
		return
	}
	own := *in
	own.known = slices.Clone(in.known)
	r.step(at, q, &own, true)
}
