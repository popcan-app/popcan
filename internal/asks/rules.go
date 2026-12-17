package asks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/store/db"
)

// Act is what an agent does in an app.
type Act string

const (
	Open   Act = "open"
	Send   Act = "send"
	Pay    Act = "pay"
	Delete Act = "delete"
)

var Acts = []Act{Open, Send, Pay, Delete}

func (a Act) Valid() bool { return slices.Contains(Acts, a) }

// Level is the owner's rule for one act in one app. Default follows the switches of the whole server.
type Level string

const (
	Default Level = ""
	Allow   Level = "allow"
	AskMe   Level = "ask"
	Never   Level = "never"
)

func (l Level) Valid() bool { return l == Default || l == Allow || l == AskMe || l == Never }

func (l Level) strict() int { return map[Level]int{Allow: 0, Default: 1, AskMe: 2, Never: 3}[l] }

// Rule answers the owner's rule for an act in an app, and nothing else decides by it.
type Rule func(ctx context.Context, app string, act Act) (Level, error)

// level is the strictest rule among all apps and acts of a request. A rule that cannot be read asks the owner.
func (s *Service) level(ctx context.Context, apps []string, acts []Act) Level {
	if s.d.Rule == nil || len(apps) == 0 || len(acts) == 0 {
		return Default
	}
	out := Allow
	for _, app := range apps {
		for _, act := range acts {
			l, err := s.d.Rule(ctx, app, act)
			if err != nil || !l.Valid() {
				l = AskMe
			}
			if l.strict() > out.strict() {
				out = l
			}
		}
	}
	return out
}

// Refuses says whether a rule of one of the apps forbids one of the acts. An earlier yes of the owner does not change that.
func (s *Service) Refuses(ctx context.Context, apps []string, acts []Act) bool {
	return s.level(ctx, apps, acts) == Never
}

// Enter asks for an act in an app whose rule says to ask first. One yes holds for the run, or for an hour of the chat or
// client it was given to.
func (s *Service) Enter(ctx context.Context, c Caller, app, name string, act Act) (Ask, error) {
	switch s.level(ctx, []string{app}, []Act{act}) {
	case Never:
		return Ask{Kind: KindConfirm, Status: StatusDenied, Caller: c.Key, App: app}, nil
	case AskMe:
	default:
		return Ask{Kind: KindConfirm, Status: StatusAllowed, Caller: c.Key, App: app}, nil
	}
	if name == "" {
		name = app
	}
	who := c.Label
	if who == "" {
		who = "An agent"
	}
	title, body := who+" wants to use "+name, "You asked to be asked before agents use this app. Your answer covers this task."
	if act == Delete {
		title, body = who+" wants to delete the data of "+name, "You asked to be asked before agents delete something in this app."
	}
	r := Request{Kind: KindConfirm, Key: "enter " + string(act) + " " + app, Title: title, Body: body, Apps: []string{app}, Acts: []Act{act}}
	since := s.d.Now().Add(-Fresh)
	if c.Run != "" {
		since = s.d.Now().Add(-freshAnswer)
	}
	old, err := s.d.Q.AskStanding(ctx, db.AskStandingParams{Caller: c.Key, Run: c.Run, Chat: c.Chat, Bind: bind(r), Since: since.Unix()})
	if err == nil {
		return askOf(old), nil
	}
	return s.Request(ctx, c, r)
}

func keyBind(r Request) string {
	sum := sha256.Sum256([]byte(r.Kind + "\x00" + r.Key))
	return hex.EncodeToString(sum[:])
}

const (
	WhyApp         = "app"
	WhyDefault     = "default"
	WhyPaymentsOff = "payments-off"
	WhyLimits      = "limits"

	GapTaps = "taps"
)

// AppRule is one line of what agents may do in an app, with what it really comes to.
type AppRule struct {
	Act       Act      `json:"act" enum:"open,send,pay,delete"`
	Level     Level    `json:"level" enum:",allow,ask,never" doc:"The owner's rule for this app; empty follows the server's settings"`
	Effective Level    `json:"effective" enum:"allow,ask,never" doc:"What happens now, with the server's settings counted in"`
	Why       string   `json:"why" enum:"app,default,payments-off,limits" doc:"What decided: the app's rule, the server's settings, automatic payments being off, or their limits"`
	Choices   []Level  `json:"choices" doc:"The levels that can be set"`
	Complete  bool     `json:"complete" doc:"Popcan recognises every such step. False means an agent can still do it by tapping the app's own buttons, which Popcan cannot tell apart"`
	Covers    []string `json:"covers" doc:"Where the rule holds: app-use is every launch, tap, text, screen and data read; skill-functions are functions that say they send, pay or delete; clear-data is an agent's command that deletes the app's data"`
	Gaps      []string `json:"gaps" doc:"What the rule does not see: taps are raw taps of an agent on the app's screen"`
}

// AppRules describes the rules of one app after every switch of the server.
func (s *Service) AppRules(ctx context.Context, app string) ([]AppRule, error) {
	p := s.d.Policy(ctx)
	out := make([]AppRule, 0, len(Acts))
	for _, act := range Acts {
		l := Default
		if s.d.Rule != nil {
			var err error
			if l, err = s.d.Rule(ctx, app, act); err != nil {
				return nil, ErrStorage
			}
		}
		r := AppRule{Act: act, Level: l, Effective: l, Why: WhyApp, Choices: []Level{Default, Allow, AskMe, Never}, Covers: []string{"skill-functions"}, Gaps: []string{GapTaps}}
		switch act {
		case Open:
			r.Complete, r.Covers, r.Gaps = true, []string{"app-use"}, []string{}
		case Delete:
			r.Covers = append(r.Covers, "clear-data")
		}
		if l == Default {
			r.Why, r.Effective = WhyDefault, Allow
			if (act == Send || act == Delete) && !p.Auto {
				r.Effective = AskMe
			}
		}
		if act == Pay && (l == Default || l == Allow) {
			switch {
			case !p.Pays:
				r.Effective, r.Why = AskMe, WhyPaymentsOff
			case p.Limit > 0 || p.DayLimit > 0:
				r.Effective, r.Why = Allow, WhyLimits
			default:
				r.Effective = Allow
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// ActsOf are the acts of the risks a skill function names.
func ActsOf(risks []string) []Act {
	var out []Act
	for _, r := range risks {
		switch strings.TrimSpace(r) {
		case "pays":
			out = append(out, Pay)
		case "sends":
			out = append(out, Send)
		case "deletes":
			out = append(out, Delete)
		}
	}
	return out
}
