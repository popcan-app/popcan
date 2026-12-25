// Package agentpolicy holds the owner's answers about what agents may do and decides by them, for the built-in agent,
// agent apps, skills, services and MCP clients alike.
package agentpolicy

import (
	"context"
	"errors"
	"slices"
	"strconv"
)

var (
	ErrPaused  = errors.New("agents are paused: the owner turned off \"Agents may work\" in Settings")
	ErrRefused = errors.New("the owner does not let agents do this; do not look for another way")
	ErrAsked   = errors.New("the owner is asked in the Inbox to allow this; make exactly the same call again after they answer, within the hour")
	ErrDenied  = errors.New("the owner did not allow this; do not ask for it again")
	// ErrNothing is a step on something that is not there, or that the caller does not reach.
	ErrNothing = errors.New("there is nothing here with this id that you can reach, so the owner was not asked; look it up again")
)

// The settings with the owner's answers.
const (
	KeyWork        = "agents.work"
	KeyRead        = "agents.read"
	KeyPhone       = "agents.phone"
	KeySignIn      = "agents.signIn"
	KeySend        = "agents.send"
	KeySMSDay      = "agents.smsDay"
	KeyMailDay     = "agents.mailDay"
	KeySpend       = "agents.spend"
	KeyPayLimit    = "agents.payLimit"
	KeyPayDayLimit = "agents.payDayLimit"
	KeyPayCurrency = "agents.payCurrency"
	KeyDelete      = "agents.delete"
)

const (
	Never = "never"
	Ask   = "ask"
	// Limit lets it go ahead up to a limit and asks above it.
	Limit = "limit"
	Yes   = "yes"

	ReadNothing = "nothing"
	ReadCodes   = "codes"
	ReadAll     = "all"
	PhoneLook   = "look"
	SignInSaved = "saved"
)

// Act is what somebody wants to do, as the owner's questions name it.
type Act string

const (
	// Work is everything no question names. It needs only the switch.
	Work Act = "work"
	// ReadSome reads what the answer about reading leaves; the source narrows it to codes and links.
	ReadSome Act = "read-some"
	// ReadPeople reads or changes contacts, which hold no codes.
	ReadPeople Act = "read-people"
	Drive      Act = "drive"
	SignIn     Act = "sign-in"
	Send       Act = "send"
	Pay        Act = "pay"
	Delete     Act = "delete"
	Call       Act = "call"
	Publish    Act = "publish"
	// Step is a step an agent asks about although no question names it, such as a request to a site or a draft with more rights.
	Step Act = "step"
	// OwnerOnly is what only the owner's own session does. It is refused without a question, whatever the answers are.
	OwnerOnly Act = "owner-only"
)

var Acts = []Act{Work, ReadSome, ReadPeople, Drive, SignIn, Send, Pay, Delete, Call, Publish, Step}

// Level says what happens with an act. The zero value asks.
type Level int

const (
	AskOwner Level = iota
	Go
	Refuse
)

// Strictest is the stricter of two levels.
func Strictest(a, b Level) Level {
	rank := map[Level]int{Go: 0, AskOwner: 1, Refuse: 2}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

type Policy struct {
	Working bool
	Read    string
	Phone   string
	SignIn  string
	Send    string
	Spend   string
	Delete  string
	// PayLimit and PayDayLimit are whole units of PayCurrency. Without both nothing is paid without asking.
	PayLimit    int64
	PayDayLimit int64
	PayCurrency string
}

// From reads the answers. One that cannot be read is the strictest of its question.
func From(get func(key string) string) Policy {
	one := func(key, strict string, known ...string) string {
		v := get(key)
		if slices.Contains(known, v) {
			return v
		}
		return strict
	}
	whole := func(key string) int64 {
		n, err := strconv.ParseInt(get(key), 10, 64)
		if err != nil || n < 0 {
			return 0
		}
		return n
	}
	return Policy{
		Working: get(KeyWork) == "true",
		Read:    one(KeyRead, ReadNothing, ReadCodes, ReadAll),
		Phone:   one(KeyPhone, PhoneLook, Yes),
		SignIn:  one(KeySignIn, Never, Ask, SignInSaved),
		Send:    one(KeySend, Never, Ask, Limit),
		Spend:   one(KeySpend, Never, Ask, Limit),
		Delete:  one(KeyDelete, Never, Ask, Yes),

		PayLimit: whole(KeyPayLimit), PayDayLimit: whole(KeyPayDayLimit), PayCurrency: get(KeyPayCurrency),
	}
}

// Alone says whether agents work without questions: a step no question names then goes ahead too.
func (p Policy) Alone() bool { return p.Send == Limit && p.Delete == Yes }

// PaysAlone says whether payments within the limits go ahead without the owner.
func (p Policy) PaysAlone() bool { return p.Spend == Limit && p.PayLimit > 0 && p.PayDayLimit > 0 }

// Decide is the only place an answer turns into what happens. An act it does not know is refused.
func (p Policy) Decide(act Act) Level {
	if !p.Working {
		return Refuse
	}
	switch act {
	case Work:
		return Go
	case ReadSome:
		return onlyIf(p.Read == ReadCodes || p.Read == ReadAll)
	case ReadPeople:
		return onlyIf(p.Read == ReadAll)
	case Drive:
		return onlyIf(p.Phone == Yes)
	case SignIn:
		return answered(p.SignIn, p.SignIn == SignInSaved)
	case Send:
		return answered(p.Send, p.Send == Limit)
	case Pay:
		return answered(p.Spend, p.PaysAlone())
	case Delete:
		return answered(p.Delete, p.Delete == Yes)
	case Call, Publish:
		return AskOwner
	case Step:
		if p.Alone() {
			return Go
		}
		return AskOwner
	}
	return Refuse
}

// Notice says whether an app's notification is listed and whether its words are shown. secret is one with a code or a link.
func (p Policy) Notice(secret bool) (listed, words bool) {
	all := p.Decide(ReadPeople) == Go
	return all || secret && p.Decide(ReadSome) == Go, all
}

func onlyIf(ok bool) Level {
	if ok {
		return Go
	}
	return Refuse
}

func answered(answer string, goes bool) Level {
	switch {
	case goes:
		return Go
	case answer == Ask || answer == Limit:
		return AskOwner
	}
	return Refuse
}

// May refuses what the owner's answers never allow. Whether something waits for them is decided where it can wait.
func (p Policy) May(act Act) error {
	if !p.Working {
		return ErrPaused
	}
	if p.Decide(act) == Refuse {
		return ErrRefused
	}
	return nil
}

// MayScope is May for the act behind a scope of the API, the tools or the needs of skills.
func (p Policy) MayScope(scope string) error {
	act, ok := OfScope(scope)
	if !ok {
		return errors.Join(ErrRefused, p.May(Work))
	}
	return p.May(act)
}

// Source reads the policy of this moment.
type Source func(ctx context.Context) Policy
