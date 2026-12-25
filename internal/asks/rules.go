package asks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/store/db"
)

// Act is what an agent does in an app.
type Act string

const (
	Open   Act = "open"
	Send   Act = "send"
	Pay    Act = "pay"
	Delete Act = "delete"
	SignIn Act = "signIn"
)

// Acts are those an app can have a rule for.
var Acts = []Act{Open, Send, Pay, Delete}

// question is the question of the owner an act belongs to. Using an app is held where the phone is reached.
func (a Act) question() agentpolicy.Act {
	switch a {
	case Open:
		return agentpolicy.Work
	case Send:
		return agentpolicy.Send
	case Pay:
		return agentpolicy.Pay
	case Delete:
		return agentpolicy.Delete
	case SignIn:
		return agentpolicy.SignIn
	}
	return agentpolicy.Act(a)
}

func (a Act) Valid() bool { return slices.Contains(Acts, a) }

// Level is the owner's rule for one act in one app. It only narrows their answers for the whole server, which Default follows.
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

// decide is the strictest of the owner's answers and the rules of the apps, and whether an app's rule made it so strict.
func (s *Service) decide(ctx context.Context, apps []string, acts []Act) (level agentpolicy.Level, byApp bool) {
	p := s.d.Policy(ctx)
	level = agentpolicy.Go
	if len(acts) == 0 {
		level = p.Decide(agentpolicy.Step)
	}
	for _, a := range acts {
		level = agentpolicy.Strictest(level, p.Decide(a.question()))
	}
	app := agentpolicy.Go
	switch s.level(ctx, apps, acts) {
	case Never:
		app = agentpolicy.Refuse
	case AskMe:
		app = agentpolicy.AskOwner
	}
	out := agentpolicy.Strictest(level, app)
	return out, app != agentpolicy.Go && out == app
}

// Decide says what happens with acts in apps before anything is asked, and whether an app's rule says so.
func (s *Service) Decide(ctx context.Context, apps []string, acts []Act) (level agentpolicy.Level, byApp bool) {
	return s.decide(ctx, apps, acts)
}

// Refuses says whether the owner never allows one of the acts. An earlier yes of theirs does not change that.
func (s *Service) Refuses(ctx context.Context, apps []string, acts []Act) bool {
	level, _ := s.decide(ctx, apps, acts)
	return level == agentpolicy.Refuse
}

// Enter asks for an act in an app when a rule or an answer says to ask first. One yes holds for the run, or for an hour of the chat or
// client it was given to.
func (s *Service) Enter(ctx context.Context, c Caller, app, name string, act Act) (Ask, error) {
	switch level, _ := s.decide(ctx, []string{app}, []Act{act}); level {
	case agentpolicy.Refuse:
		return Ask{Kind: KindConfirm, Status: StatusDenied, Caller: c.Key, App: app}, nil
	case agentpolicy.Go:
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
		title, body = who+" wants to delete the data of "+name, "You asked to be asked before agents delete something."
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
	WhyApp     = "app"
	WhyDefault = "default"
	WhyLimits  = "limits"

	GapTaps = "taps"
)

// AppRule is one line of what agents may do in an app, with what it really comes to.
type AppRule struct {
	Act       Act      `json:"act" enum:"open,send,pay,delete"`
	Level     Level    `json:"level" enum:",allow,ask,never" doc:"The owner's rule for this app; empty follows the server's settings"`
	Effective Level    `json:"effective" enum:"allow,ask,never" doc:"What happens now, with the server's settings counted in"`
	Why       string   `json:"why" enum:"app,default,limits" doc:"What decided: the app's rule, the owner's answers for the whole server, or the limits of payments"`
	Choices   []Level  `json:"choices" doc:"The levels worth offering; allow is missing where the server's settings are stricter, since a rule only narrows them"`
	Complete  bool     `json:"complete" doc:"Popcan recognises every such step. False means an agent can still do it by tapping the app's own buttons, which Popcan cannot tell apart"`
	Covers    []string `json:"covers" doc:"Where the rule holds: app-use is every launch, tap, text, screen and data read; skill-functions are functions that say they send, pay or delete; clear-data is an agent's command that deletes the app's data"`
	Gaps      []string `json:"gaps" doc:"What the rule does not see: taps are raw taps of an agent on the app's screen"`
}

// AppRules describes the rules of one app with the owner's answers counted in.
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
		r := AppRule{Act: act, Level: l, Effective: l, Why: WhyApp, Choices: []Level{Default, AskMe, Never}, Covers: []string{"skill-functions"}, Gaps: []string{GapTaps}}
		switch act {
		case Open:
			r.Complete, r.Covers, r.Gaps = true, []string{"app-use"}, []string{}
		case Delete:
			r.Covers = append(r.Covers, "clear-data")
		}
		server := map[agentpolicy.Level]Level{agentpolicy.Go: Allow, agentpolicy.AskOwner: AskMe, agentpolicy.Refuse: Never}[p.Decide(act.question())]
		if server == Allow {
			r.Choices = []Level{Default, Allow, AskMe, Never}
		}
		if l == Default || server.strict() > l.strict() {
			r.Effective, r.Why = server, WhyDefault
		}
		if act == Pay && r.Effective == Allow {
			r.Why = WhyLimits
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
		case "signsIn":
			out = append(out, SignIn)
		}
	}
	return out
}
