package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	AskQuestion = "question"
	AskConfirm  = "confirm"
	AskPay      = "pay"

	riskPays = "pays"
	// wholeRun is asked about without a step, so the yes also fits the run that goes on from a later one.
	wholeRun     = "the run"
	maxAskCalls  = 20
	maxAskTitle  = 200
	maxAskText   = 2000
	maxAskParams = 4000
)

// AskCaller is the run that asks. After is the waiting run it goes on from; drafts and dry runs are never continued.
type AskCaller struct {
	Skill string
	Run   string
	After string
	Draft bool
}

type AskRequest struct {
	Kind    string
	Action  string
	Step    int
	Title   string
	Text    string
	Details string
	Fields  []askform.AskField
	Payment askform.AskPayment
	// OnlyOwner is never answered by the switch that lets payments go ahead.
	OnlyOwner bool
	// Apps are the app targets of the run, its own app first, and Risk what the function says it does there.
	Apps []string
	Risk []string
}

// Rules are the owner's rules for the apps of a run. Enter answers like Asks.Request.
type Rules interface {
	Enter(ctx context.Context, c AskCaller, app string) error
	Refuses(ctx context.Context, apps, risks []string) bool
}

// ErrRefused ends a run whose payment or change the owner did not allow.
var ErrRefused = fmt.Errorf("%w: the owner did not allow it", scripthost.ErrScript)

// Asks is how a run reaches the owner. Request answers ErrWaiting when the owner has to answer first, and ErrRefused when they said no.
type Asks interface {
	Request(ctx context.Context, c AskCaller, r AskRequest) (answer json.RawMessage, err error)
}

const harmlessJS = `function (f) {
  var m = this, done = function () { m.__harmless(false) };
  m.__harmless(true);
  var r;
  try { r = f(); } catch (e) { done(); throw e; }
  if (r && typeof r.then === "function") return r.then(function (v) { done(); return v }, function (e) { done(); throw e });
  done();
  return r;
}`

func askErr(format string, a ...any) error {
	return fmt.Errorf("%w: %s", scripthost.ErrScript, fmt.Sprintf(format, a...))
}

func (st *runState) has(risk string) bool { return slices.Contains(st.risk, risk) }

func (st *runState) askCaller() AskCaller {
	slug, _, _ := ParseRef(st.ref)
	return AskCaller{Skill: slug, Run: st.run, After: st.hooks.ResumeOf, Draft: st.hooks.Draft || st.dry}
}

// ask puts one request to the owner. A run that waits starts the step again later, so nothing may have happened in it yet.
func (st *runState) ask(ctx context.Context, name string, r AskRequest) (json.RawMessage, error) {
	st.mu.Lock()
	st.asked++
	asked, late := st.asked, st.outside || st.inStep && st.effect
	if st.inStep && name != wholeRun {
		r.Step = st.current
	}
	if st.dry && r.Kind != AskQuestion {
		st.stopped = st.where(name)
		st.mu.Unlock()
		return nil, ErrStopped
	}
	st.mu.Unlock()
	r.Apps, r.Risk = st.apps, st.risk
	switch {
	case asked > maxAskCalls:
		return nil, askErr("a run asks the owner at most %d times", maxAskCalls)
	case late:
		return nil, askErr("%s comes after something that paid, sent or deleted, and that cannot run again: ask first, at the start of a step, and keep such changes inside steps", name)
	}
	if st.s.deps.Asks == nil {
		return nil, commErr(ErrCommUnavailable)
	}
	v, err := st.s.deps.Asks.Request(ctx, st.askCaller(), r)
	if errors.Is(err, ErrRefused) {
		st.mu.Lock()
		st.refused = true
		st.mu.Unlock()
	}
	if err == nil || errors.Is(err, ErrWaiting) || errors.Is(err, scripthost.ErrScript) {
		return v, err
	}
	return nil, commErr(err)
}

// where names a call for the report of a dry run. The caller holds mu.
func (st *runState) where(name string) string {
	if !st.inStep {
		return name
	}
	return name + " in step " + strconv.Itoa(st.current) + " " + textcap.Line(st.name, 80)
}

// gate lets a change of a function that pays, sends or deletes go ahead once the owner, or their answers in the settings, agreed.
// A payment the function asked for opens only its own step; without one the whole run is one question with no amount.
func (st *runState) gate(ctx context.Context) error {
	st.gateMu.Lock()
	defer st.gateMu.Unlock()
	st.mu.Lock()
	step := 0
	if st.inStep {
		step = st.current
	}
	open := st.agreedTo() || st.paid[step] && st.has(riskPays)
	st.mu.Unlock()
	if err := st.refuses(ctx); err != nil {
		return err
	}
	if open || st.s.deps.Asks == nil {
		return nil
	}
	r := AskRequest{Kind: AskConfirm, Title: textcap.Line(st.why, maxAskTitle), Action: st.action(string(st.params)), Details: st.paramText()}
	if st.has(riskPays) {
		r.Kind, r.Text = AskPay, "The skill does not say how much it pays. Your answer covers this whole run."
	} else {
		r.Text = runDoes(st.risk)
	}
	if r.Title == "" {
		r.Title = "Run " + st.ref
	}
	name := wholeRun
	if r.Kind == AskPay {
		name = "the first change"
	}
	if _, err := st.ask(ctx, name, r); err != nil {
		return err
	}
	st.mu.Lock()
	st.open = true
	st.mu.Unlock()
	return nil
}

// agreedTo says whether the whole run was agreed to already. The caller holds mu.
func (st *runState) agreedTo() bool {
	return st.open || st.hooks.ResumeOf == "" && st.hooks.Confirmed != "" && st.hooks.Confirmed == st.tree
}

// onlySends says whether sending is all the function says it does.
func (st *runState) onlySends() bool {
	return st.has(riskSends) && !slices.ContainsFunc(st.risk, func(r string) bool { return r != riskSends })
}

// refuses ends a run whose function does something the owner never allows, whatever they agreed to before.
func (st *runState) refuses(ctx context.Context) error {
	st.mu.Lock()
	refused := st.refused
	st.mu.Unlock()
	if rules := st.s.deps.Rules; !refused && rules != nil && rules.Refuses(ctx, st.apps, st.risk) {
		refused = true
		st.mu.Lock()
		st.refused = true
		st.mu.Unlock()
	}
	if refused {
		return ErrRefused
	}
	return nil
}

func (s *Service) may(ctx context.Context, own bool, need string) error {
	if s.deps.May == nil {
		return nil
	}
	if err := s.deps.May(ctx, own, need); err != nil {
		return fmt.Errorf("%w: %w", scripthost.ErrCapability, err)
	}
	return nil
}

func runDoes(risk []string) string {
	var does []string
	if some := slices.DeleteFunc(slices.Clone(risk), func(r string) bool { return r == riskSignsIn }); len(some) > 0 {
		does = append(does, strings.Join(some, " and ")+" something")
	}
	if slices.Contains(risk, riskSignsIn) {
		does = append(does, "signs in")
	}
	return "This run " + strings.Join(does, " and ") + "."
}

// enter asks for the apps of the run whose rule says to ask first, before anything of the run happened.
func (st *runState) enter(ctx context.Context) error {
	if st.s.deps.Rules == nil {
		return nil
	}
	for _, app := range st.apps {
		if err := st.s.deps.Rules.Enter(ctx, st.askCaller(), app); err != nil {
			if errors.Is(err, ErrWaiting) || errors.Is(err, scripthost.ErrScript) {
				return err
			}
			return commErr(err)
		}
	}
	return nil
}

// Targets are the apps a run of the function acts in, the skill's own first.
func (g Grant) Targets(profile int) []string { return runTargets(g.Skill.Meta, g.Needs, profile) }

// runTargets are the apps a run acts in, the skill's own first, as targets of its profile.
func runTargets(m Meta, needs []string, profile int) []string {
	apps := runApps(m, needs)
	if i := slices.Index(apps, m.App); i > 0 {
		apps = slices.Insert(slices.Delete(apps, i, i+1), 0, m.App)
	}
	for i := range apps {
		apps[i] = deviceapi.FormatAppTarget(apps[i], profile)
	}
	return apps
}

// card asks the owner before a card of Stash is typed, whatever the payment switch says. The yes covers the run.
func (st *runState) card(ctx context.Context, sl declare.DeclaredSlot, place string) error {
	if !st.has(riskPays) {
		return askErr(`a card needs the risk "pays" on the function`)
	}
	if _, err := st.ask(ctx, wholeRun, AskRequest{
		Kind: AskPay, Title: textcap.Line("Pay with "+sl.Title+" in "+place, maxAskTitle), Text: "The skill types this card. Your answer covers this whole run.",
		Action: st.action("card " + sl.Key + " " + place), Details: st.paramText(), OnlyOwner: true,
	}); err != nil {
		return err
	}
	st.mu.Lock()
	st.open = true
	st.mu.Unlock()
	return nil
}

// action ties a request to the exact version of the code and what it was called with.
func (st *runState) action(what string) string { return st.ref + "@" + st.tree + "\n" + what }

func (st *runState) paramText() string {
	p := string(st.params)
	if p == "" || p == "{}" || p == "null" {
		return ""
	}
	if st.s.deps.Hide != nil {
		p = string(st.s.deps.Hide([]byte(p)))
	}
	return textcap.Clean(p, maxAskParams)
}

type askText struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

func (t askText) check() error {
	if strings.TrimSpace(t.Title) == "" || !textcap.Valid(t.Title, maxAskTitle) || !textcap.Valid(t.Text, maxAskText) {
		return errArgs
	}
	return nil
}

func (st *runState) askModule() scripthost.Module {
	return askFuncs(st.ask, st.agreed, st.has, st.action, func(on bool) {
		st.mu.Lock()
		defer st.mu.Unlock()
		if on {
			st.harmless++
		} else if st.harmless > 0 {
			st.harmless--
		}
	})
}

// agreed opens what the owner agreed to: a payment its own step, a confirmation the rest of the run.
func (st *runState) agreed(kind string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	switch {
	case kind == AskPay && st.inStep:
		st.paid[st.current] = true
	case kind == AskPay:
		st.paid[0] = true
	case !st.has(riskPays):
		st.open = true
	}
}

func askFuncs(ask func(context.Context, string, AskRequest) (json.RawMessage, error), agreed func(string), has func(string) bool, action func(string) string, harmless func(bool)) scripthost.Module {
	return scripthost.Module{
		"question": {Call: func(ctx context.Context, a []any) (any, error) {
			var in struct {
				askText
				Fields []askform.AskField `json:"fields"`
			}
			if len(a) == 0 || a[0] == nil || optObject(a, 0, &in) != nil || in.check() != nil {
				return nil, errArgs
			}
			for i, f := range in.Fields {
				// A script knows only the values it named, so nothing else may come back.
				in.Fields[i].Options, in.Fields[i].Several, in.Fields[i].Own = askform.OptionsOf(askform.Labels(f.Options)...), false, false
			}
			fields, err := askform.Clean(in.Fields)
			if err == nil && askform.Secret(in.Title) {
				err = errors.New("ask for a password or a code with signin.request")
			}
			if err != nil {
				return nil, askErr("%s", strings.TrimPrefix(err.Error(), "askform: "))
			}
			raw, err := ask(ctx, "ask.question", AskRequest{Kind: AskQuestion, Title: in.Title, Text: in.Text, Fields: fields})
			if err != nil {
				return nil, err
			}
			var out map[string]any
			if json.Unmarshal(raw, &out) != nil {
				return nil, errArgs
			}
			return out, nil
		}},
		"confirm": {Call: func(ctx context.Context, a []any) (any, error) {
			var in askText
			if len(a) == 0 || a[0] == nil || optObject(a, 0, &in) != nil || in.check() != nil {
				return nil, errArgs
			}
			if _, err := ask(ctx, "ask.confirm", AskRequest{Kind: AskConfirm, Title: in.Title, Text: in.Text, Action: action("confirm")}); err != nil {
				return nil, err
			}
			agreed(AskConfirm)
			return nil, nil
		}},
		"payment": {Call: func(ctx context.Context, a []any) (any, error) {
			var in struct {
				Amount   any    `json:"amount"`
				Currency string `json:"currency"`
				To       string `json:"to"`
				For      string `json:"for"`
			}
			if len(a) == 0 || a[0] == nil || optObject(a, 0, &in) != nil || strings.TrimSpace(in.To) == "" || !textcap.Valid(in.To, maxAskTitle) || !textcap.Valid(in.For, maxAskText) {
				return nil, errArgs
			}
			if !has(riskPays) {
				return nil, askErr(`ask.payment needs the risk "pays" on the function`)
			}
			p, err := payment(in.Amount, in.Currency, in.To)
			if err != nil {
				return nil, err
			}
			title := "Pay " + strings.TrimSpace(p.Amount+" "+p.Currency) + " to " + p.To
			if p.Amount == "" {
				title = "Pay " + p.To
			}
			if _, err := ask(ctx, "ask.payment", AskRequest{Kind: AskPay, Title: textcap.Line(title, maxAskTitle), Text: in.For, Action: action("payment"), Payment: p}); err != nil {
				return nil, err
			}
			agreed(AskPay)
			return nil, nil
		}},
		"harmless": {JS: harmlessJS},
		"__harmless": {Call: func(_ context.Context, a []any) (any, error) {
			on, ok := false, false
			if len(a) > 0 {
				on, ok = a[0].(bool)
			}
			if !ok {
				return nil, errArgs
			}
			harmless(on)
			return nil, nil
		}},
	}
}

func payment(amount any, currency, to string) (askform.AskPayment, error) {
	p := askform.AskPayment{To: textcap.Line(to, maxAskTitle)}
	var text string
	switch v := amount.(type) {
	case nil:
		if currency != "" {
			return p, askErr("give the amount with its currency, or leave out both when it is not known")
		}
		return p, nil
	case string:
		text = strings.TrimSpace(v)
	case float64:
		text = strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return p, errArgs
	}
	milli, ok := askform.Amount(text)
	if !ok || !askform.Currency(currency) {
		return p, askErr(`amount is a number such as 12.50 and currency a code such as "EUR"`)
	}
	p.Amount, p.Currency = askform.FormatAmount(milli), currency
	return p, nil
}

// testAskModule agrees to everything and answers every field with a fitting value, or with fixtures/answers.json.
func testAskModule(files scripthost.Files) scripthost.Module {
	given := map[string]json.RawMessage{}
	if raw, ok := files["fixtures/answers.json"]; ok {
		_ = json.Unmarshal([]byte(raw), &given)
	}
	ask := func(_ context.Context, _ string, r AskRequest) (json.RawMessage, error) {
		if r.Kind != AskQuestion {
			return nil, nil
		}
		out := map[string]any{}
		for _, f := range r.Fields {
			if v, ok := given[f.Name]; ok {
				out[f.Name] = v
				continue
			}
			out[f.Name] = sampleAnswer(f)
		}
		b, err := json.Marshal(out)
		if err != nil {
			return nil, errArgs
		}
		v, err := askform.Decode(r.Fields, b)
		if err != nil {
			return nil, askErr("fixtures/answers.json: %s", strings.TrimPrefix(err.Error(), "askform: "))
		}
		return v, nil
	}
	return askFuncs(ask, func(string) {}, func(string) bool { return true }, func(s string) string { return s }, func(bool) {})
}

func sampleAnswer(f askform.AskField) any {
	if len(f.Options) > 0 {
		return f.Options[0].Label
	}
	switch f.Kind {
	case askform.KindDate:
		return "2026-01-01"
	case askform.KindBoolean:
		return true
	case askform.KindNumber, askform.KindInteger:
		switch {
		case f.Min != nil:
			return *f.Min
		case f.Max != nil:
			return *f.Max
		}
		return 1
	}
	return "test"
}
