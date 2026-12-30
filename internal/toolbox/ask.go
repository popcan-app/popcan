package toolbox

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/cards"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	// CardAsk is the key of an ask card's private part: the one-time code its button sends back.
	CardAsk    = "app.popcan/ask"
	askScope   = "inbox.write"
	inboxPath  = "/inbox/"
	maxAskWait = 170 * time.Second
	askWait    = 2 * time.Minute
	askHint    = "ask_owner only asks the owner a question; to wait for a skill run call runs_wait"
)

// Question is what an agent asks the owner: one of the options, free text, or a form.
type Question struct {
	Title   string
	Text    string
	Options []string
	// Own lets the owner answer in their own words beside the options.
	Own    bool
	Fields []askform.AskField
}

// Asker puts a question to the owner in the Inbox and reads its answer.
type Asker interface {
	Ask(ctx context.Context, c Caller, q Question) (asks.Ask, error)
	// Answer reads the caller's own request, waiting for the owner at most wait.
	Answer(ctx context.Context, c Caller, id string, wait time.Duration) (asks.Ask, error)
	Get(ctx context.Context, id string) (asks.Ask, error)
	OfRun(ctx context.Context, run string) []asks.Ask
	// Code makes the one-time code of a card shown to this caller's client, and Reply spends it.
	Code(ctx context.Context, c Caller, id string) string
	Reply(ctx context.Context, c Caller, id, code string, r asks.Reply) (asks.Ask, error)
}

type askStatus struct {
	ID        string              `json:"id"`
	Kind      string              `json:"kind,omitempty"`
	Status    string              `json:"status"`
	Title     string              `json:"title,omitempty"`
	Answer    string              `json:"answer,omitempty"`
	Values    json.RawMessage     `json:"values,omitempty"`
	Payment   *askform.AskPayment `json:"payment,omitempty"`
	Missing   []string            `json:"missing,omitempty"`
	ExpiresAt int64               `json:"expiresAt,omitempty"`
	Link      string              `json:"link,omitempty"`
	Next      string              `json:"next,omitempty"`
}

func askLink(ctx context.Context, a asks.Ask) string {
	origin, _ := ctx.Value(originKey{}).(string)
	return origin + inboxPath + a.Item
}

func askStatusOf(ctx context.Context, a asks.Ask) askStatus {
	out := askStatus{ID: a.ID, Kind: a.Kind, Status: a.Status, Title: a.Title, Payment: a.Payment}
	switch a.Status {
	case asks.StatusPending:
		out.ExpiresAt, out.Link = a.ExpiresAt, askLink(ctx, a)
		out.Next = "The owner is asked in the Inbox, at the link, and on a card where your client shows one. If they see no card, give them the link. Then call ask_owner with the id to wait."
		if a.Run != "" {
			out.Next = "The owner is asked in the Inbox, at the link, and on a card where your client shows one. The run goes on by itself after the answer: call runs_wait with run."
		} else if a.Unattended {
			out.Status = WaitingOwner
			out.Next = "Nobody waits here, so the phone was released and the question stays in the Inbox for a day. Stop now. A scheduled chat goes on by itself after the answer; any other client calls ask_owner with the id later."
		} else if a.Chat != "" {
			out.Next = "The question stays open for a day and this chat goes on by itself after the answer. Say in one sentence what you wait for, then stop."
		}
	case asks.StatusAnswered:
		if len(a.Fields) > 0 {
			out.Values = json.RawMessage(a.Answer)
		} else {
			out.Answer = a.Answer
		}
	case asks.StatusDenied:
		out.Next = "The owner said no. Do not ask again for the same thing."
	case asks.StatusExpired:
		out.Next = "Nobody answered in time. Ask again only when the owner is there."
	}
	return out
}

type askCard struct {
	askStatus
	Who     string             `json:"who"`
	Text    string             `json:"text,omitempty"`
	Options []string           `json:"options"`
	Fields  []askform.AskField `json:"fields"`
}

func (d Deps) askResult(ctx context.Context, c Caller, a asks.Ask, options, missing []string) (Result, error) {
	st := askStatusOf(ctx, a)
	st.Missing = missing
	res, err := jsonText(st)
	if err != nil || a.Status != asks.StatusPending {
		return res, err
	}
	text := a.Body
	if a.Limit != nil {
		text = strings.TrimSpace(text + "\n\n" + a.Limit.Why())
	}
	card := askCard{askStatus: st, Who: a.Who, Text: text, Options: options, Fields: a.Fields}
	card.Status = a.Status
	if card.Options == nil {
		card.Options = []string{}
	}
	if card.Fields == nil {
		card.Fields = []askform.AskField{}
	}
	data, err := json.Marshal(card)
	if err != nil {
		return Result{}, err
	}
	res.Card = &Card{Name: cards.Ask, Data: data, Confirms: a.Kind != asks.KindQuestion, Private: func(ctx context.Context) map[string]any {
		if !answersCards(c) {
			return nil
		}
		return map[string]any{CardAsk: map[string]any{"code": d.Owner.Code(ctx, c, a.ID)}}
	}}
	return res, nil
}

// answersCards: the owner sits only behind a client's token that is not marked as running with nobody watching.
func answersCards(c Caller) bool { return c.Kind == "token" && !c.Unattended }

// ofRun finds a request of a skill run the caller may see.
func (d Deps) askOfRun(ctx context.Context, c Caller, id string) (asks.Ask, error) {
	a, err := d.Owner.Get(ctx, id)
	if err != nil || a.Run == "" || d.Runs == nil {
		return asks.Ask{}, ErrQuestion
	}
	if _, err := ownRun(ctx, d, c, a.Run); err != nil {
		return asks.Ask{}, ErrQuestion
	}
	return a, nil
}

// missingOf makes a form for the required parameters of a function the caller did not give.
func (d Deps) missingOf(ctx context.Context, c Caller, ref string, params json.RawMessage) (Question, []string, error) {
	slug, fn, err := skills.ParseRef(ref)
	if err != nil || d.Skills == nil {
		return Question{}, nil, ErrArgs
	}
	g, err := d.Skills.Authorize(ctx, c.Skills(), slug, fn)
	if err != nil {
		return Question{}, nil, err
	}
	fields, rest, err := askform.Missing(g.Function.Params, params)
	if err != nil {
		return Question{}, nil, fmt.Errorf("%w: params is an object", ErrArgs)
	}
	if len(fields) == 0 {
		if len(rest) > 0 {
			return Question{}, nil, fmt.Errorf("%w: no form fits %s; find the value yourself or ask with question", ErrArgs, strings.Join(rest, ", "))
		}
		return Question{}, nil, fmt.Errorf("%w: no required parameter is missing; call skills_call", ErrArgs)
	}
	title := g.Function.Why
	if title == "" {
		title = g.Skill.Meta.Name
	}
	return Question{Title: title, Text: "The skill " + g.Skill.Meta.Name + " needs this to start.", Fields: fields}, rest, nil
}

func fieldProps() prop {
	return array("A form with several fields; never a password, code or card number", object("", map[string]prop{
		"name": str("Key in the answer", askform.MaxName), "kind": enum("", askform.Kinds...), "label": str("", askform.MaxLabel), "hint": str("", askform.MaxHint),
		"options": array("For choice and size", str("", askform.MaxOption), askform.MaxOptions),
		"min":     {"type": "number"}, "max": {"type": "number"}, "optional": {"type": "boolean"},
	}, "name", "kind"), askform.MaxFields)
}

func askTools(d Deps) []Tool {
	return []Tool{
		{
			Name: "ask_owner", Scope: askScope, Mutates: true,
			Description: "Ask the owner a question, on a card in the chat and in the Inbox: free text, one of options, or a form of fields. With skill and params, a form for the required parameters you do not know. With request, show the confirmation or question a run of yours waits for. Without an answer yet it returns the question id; call again with that id to wait. Only for questions to the owner, never to pause: wait for a skill run with runs_wait.",
			Schema: obj(map[string]prop{
				"question": str("The question", asks.MaxTitle),
				"text":     str("More about it", 2000),
				"options":  array("Answers to pick from", str("", 200), 8),
				"fields":   fieldProps(),
				"skill":    str("slug#function whose missing parameters to ask for", 130),
				"params":   anyValue("The parameters you already have"),
				"request":  str("A request from a run that waits for the owner", 64),
				"id":       str("A question asked before", 64),
				"waitMs":   integer("How long to wait", 0, int(maxAskWait/time.Millisecond)),
			}),
			Card: &CardSpec{Name: cards.Ask, Calls: []string{"ask_answer"}},
			Call: d.askOwner,
		},
		{
			Name: "ask_answer", Scope: askScope, Mutates: true, Group: GroupCard,
			Description: "What the owner pressed on an ask card, with the card's one-time code.",
			Schema: obj(map[string]prop{
				"id": str("", 64), "code": str("The card's one-time code", 64), "answer": str("", askform.MaxAnswer), "deny": {"type": "boolean"},
			}, "id", "code"),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					ID     string `json:"id"`
					Code   string `json:"code"`
					Answer string `json:"answer"`
					Deny   bool   `json:"deny"`
				}](args)
				if err != nil {
					return Result{}, ErrArgs
				}
				if !answersCards(c) {
					return Result{}, asks.ErrCode
				}
				a, err := d.Owner.Reply(ctx, c, in.ID, in.Code, asks.Reply{Deny: in.Deny, Answer: in.Answer})
				if err != nil {
					return Result{}, err
				}
				return jsonText(map[string]string{"id": a.ID, "status": a.Status})
			},
		},
	}
}

func (d Deps) askOwner(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
	in, err := decode[struct {
		Question string             `json:"question"`
		Text     string             `json:"text"`
		Options  []string           `json:"options"`
		Fields   []askform.AskField `json:"fields"`
		Skill    string             `json:"skill"`
		Params   json.RawMessage    `json:"params"`
		Request  string             `json:"request"`
		ID       string             `json:"id"`
		WaitMs   *int               `json:"waitMs"`
	}](args)
	if err != nil {
		return Result{}, err
	}
	if in.Request != "" {
		a, err := d.askOfRun(ctx, c, in.Request)
		if err != nil {
			return Result{}, err
		}
		return d.askResult(ctx, c, a, nil, nil)
	}
	wait := askWait
	if in.ID == "" && c.Kind == "token" {
		// The card shows only once the call ends.
		wait = 0
	}
	if in.WaitMs != nil && *in.WaitMs > 0 {
		wait = time.Duration(*in.WaitMs) * time.Millisecond
	}
	if c.Unattended {
		wait = 0
	}
	var missing []string
	if in.ID == "" {
		q := Question{Title: in.Question, Text: in.Text, Options: in.Options, Own: len(in.Options) > 0, Fields: in.Fields}
		if in.Skill != "" {
			if q, missing, err = d.missingOf(ctx, c, in.Skill, in.Params); err != nil {
				return Result{}, err
			}
		}
		if strings.TrimSpace(q.Title) == "" {
			return Result{}, fmt.Errorf("%w: question is empty; %s", ErrArgs, askHint)
		}
		if len(q.Options) > 0 && len(q.Fields) > 0 {
			return Result{}, fmt.Errorf("%w: give options or fields, not both", ErrArgs)
		}
		a, err := d.Owner.Ask(ctx, c, q)
		if err != nil {
			return Result{}, err
		}
		if a.Status == asks.StatusPending && c.Unattended {
			d.releasePhone(ctx, c)
		}
		in.ID = a.ID
	}
	a, err := d.Owner.Answer(ctx, c, in.ID, wait)
	if errors.Is(err, ErrQuestion) {
		return Result{}, fmt.Errorf("%w; %s", err, askHint)
	}
	if err != nil {
		return Result{}, err
	}
	return d.askResult(ctx, c, a, in.Options, missing)
}

func askMessage(err error) (string, bool) {
	for _, known := range []error{asks.ErrInvalid, asks.ErrNotFound, asks.ErrClosed, asks.ErrCode, asks.ErrFull, asks.ErrStorage, askform.ErrInvalid} {
		if errors.Is(err, known) {
			return strings.TrimPrefix(strings.TrimPrefix(err.Error(), "asks: "), "askform: "), true
		}
	}
	return "", false
}

type runRequest struct {
	ID      string              `json:"id"`
	Kind    string              `json:"kind"`
	Title   string              `json:"title"`
	Payment *askform.AskPayment `json:"payment,omitempty"`
	Why     string              `json:"why,omitempty"`
	Link    string              `json:"link"`
}

// requestsOf are what a waiting run asks the owner, apart from sign-ins.
func (d Deps) requestsOf(ctx context.Context, r runs.SkillRun) []runRequest {
	if d.Owner == nil || r.Status != runs.StatusWaiting {
		return nil
	}
	var out []runRequest
	for _, a := range d.Owner.OfRun(ctx, r.ID) {
		if a.Status == asks.StatusPending {
			q := runRequest{ID: a.ID, Kind: a.Kind, Title: a.Title, Payment: a.Payment, Link: askLink(ctx, a)}
			if a.Limit != nil {
				q.Why = a.Limit.Note()
			}
			out = append(out, q)
		}
	}
	return out
}

const kindSignIn = "signin"

// awaited names a request a run waits for, without what it asks about or where it is answered.
type awaited struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
}

// waitsFor are all open requests of a waiting run, sign-ins too. The caller was checked against the run before.
func (d Deps) waitsFor(ctx context.Context, r runs.SkillRun) []awaited {
	var out []awaited
	for _, q := range d.requestsOf(ctx, r) {
		out = append(out, awaited{ID: q.ID, Kind: q.Kind, Title: q.Title})
	}
	if d.SignIn == nil || r.Status != runs.StatusWaiting {
		return out
	}
	for _, t := range d.SignIn.OfRun(ctx, r.ID) {
		if t.Status == signin.StatusPending {
			out = append(out, awaited{ID: t.ID, Kind: kindSignIn, Title: textcap.Line("Sign in to "+cmp.Or(t.Label, t.Site, t.App), asks.MaxTitle)})
		}
	}
	return out
}
