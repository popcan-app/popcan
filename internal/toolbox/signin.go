package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/cards"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/work"
)

const (
	// CardSignIn is the key of a sign-in card's private part: the answer code. What Stash holds for the place is shown only in the panel.
	CardSignIn  = "app.popcan/signin"
	signInScope = "devices.control"
	signInPath  = "/sign-in/"
	maxSignWait = 170 * time.Second
	codeGlance  = 200 * time.Millisecond
	// WaitingOwner is the status of a request an unattended caller does not wait for.
	WaitingOwner = "waiting for the owner"
	byOwnerNext  = "The owner signed in on the phone themselves. There is nothing to type: look at the screen and go on."
)

type originKey struct{}

// WithOrigin tells tools under which address the caller reached Popcan, for links they hand out.
func WithOrigin(ctx context.Context, origin string) context.Context {
	return context.WithValue(ctx, originKey{}, origin)
}

func signInLink(ctx context.Context, id string) string {
	origin, _ := ctx.Value(originKey{}).(string)
	return origin + signInPath + id
}

func (c Caller) reader() string {
	if c.Client != "" {
		return "mcp"
	}
	switch c.Kind {
	case "owner":
		return ""
	case "token":
		return "mcp"
	}
	return "agents"
}

func (d Deps) signInCaller(ctx context.Context, c Caller) signin.Caller {
	out := signin.Caller{Key: c.key(), Label: label(c), Reader: c.reader(), Unattended: c.Unattended, Chat: chatref.Chat(ctx)}
	if r, ok := chatref.From(ctx); ok && r.Agent != "" {
		out.Label = r.Agent
	}
	if d.Signals == nil || d.CodeAccess == nil {
		return out
	}
	wk := d.callerWork(ctx, c)
	if wk == nil {
		return out
	}
	acc := d.CodeAccess(ctx, c)
	out.Code = func(ctx context.Context, app, _ string) string {
		s, err := d.Signals.Wait(ctx, wk.ID, acc, signals.Query{Kind: signals.KindOTP, App: app}, codeGlance)
		if err != nil || s.Lure {
			return ""
		}
		return s.Code
	}
	return out
}

func (d Deps) callerWork(ctx context.Context, c Caller) *work.Work {
	if w, ok := work.From(ctx); ok {
		return w
	}
	if d.Works != nil {
		if w, _, ok := d.Works.Holding(c.key(), nil); ok {
			return w
		}
	}
	return nil
}

type signInStatus struct {
	ID        string   `json:"id"`
	Status    string   `json:"status"`
	App       string   `json:"app,omitempty"`
	Site      string   `json:"site,omitempty"`
	Fields    []string `json:"fields"`
	Asked     []string `json:"asked,omitempty"`
	Reference string   `json:"reference,omitempty"`
	ExpiresAt int64    `json:"expiresAt,omitempty"`
	Link      string   `json:"link,omitempty"`
	Next      string   `json:"next"`
}

func (d Deps) signInStatus(ctx context.Context, t signin.Ticket) signInStatus {
	out := signInStatus{ID: t.ID, Status: t.Status, App: t.App, Site: t.Site, Fields: t.Fields}
	switch t.Status {
	case signin.StatusAnswered:
		out.Reference = t.Reference
		if t.ByOwner {
			out.Next = byOwnerNext
			break
		}
		out.Next = "Type each field with device_fill_secret, this reference and the field's name. You never see the values."
	case signin.StatusDenied:
		out.Next = "The owner does not want to sign in. Do not ask again for the same thing; go on without it or tell them."
	case signin.StatusExpired:
		out.Next = "Nobody answered in time. Ask again only when the owner is there."
	default:
		out.Asked, out.ExpiresAt, out.Link = t.Asked, t.ExpiresAt, signInLink(ctx, t.ID)
		if t.ByOwner {
			out.Next = "The owner signs in on the phone themselves right now. Leave the phone alone and call credentials_wait with the id."
			if t.Unattended {
				out.Status = WaitingOwner
				out.Next = "The owner signs in on the phone themselves. Stop now and leave the phone alone; a scheduled chat goes on by itself after it, any other client calls credentials_wait with the id later."
			}
			break
		}
		out.Next = "The owner is asked in the Inbox, at the link, and on a card where your client shows one. If they see no card, give them the link. Then call credentials_wait with the id. Never ask for the values in the chat."
		if t.Unattended {
			out.Status = WaitingOwner
			out.Next = "Nobody waits here, so the phone was released and the request stays in the Inbox for a day. Stop now. A scheduled chat goes on by itself after the answer; any other client calls credentials_wait with the id later. Then do not repeat steps that already paid, sent or deleted."
		}
	}
	return out
}

type signInCard struct {
	ID        string               `json:"id"`
	Status    string               `json:"status"`
	Label     string               `json:"label"`
	Package   string               `json:"package,omitempty"`
	Site      string               `json:"site,omitempty"`
	Who       string               `json:"who"`
	Reason    string               `json:"reason"`
	Fields    []signin.SignInField `json:"fields"`
	Changed   bool                 `json:"changed"`
	ExpiresAt int64                `json:"expiresAt"`
	PublicKey string               `json:"publicKey"`
	Link      string               `json:"link"`
	Reference string               `json:"reference,omitempty"`
	Next      string               `json:"next"`
}

// releasePhone lets go of the phone while an unattended caller waits for the owner.
func (d Deps) releasePhone(ctx context.Context, c Caller) {
	if w := d.callerWork(ctx, c); w != nil && d.Works != nil {
		d.Works.Release(w)
	}
}

func signInTools(d Deps) []Tool {
	return []Tool{
		{
			Name: "credentials_request", Scope: signInScope, Mutates: true,
			Description: "Get a login, password, one-time code or other secret for an app or site without ever seeing it. Answers at once with a reference when Stash has it or a code already arrived; otherwise the owner is asked on a card, in the Inbox and at a link, and you call credentials_wait. Type the values with device_fill_secret. Never ask the owner to write a password in the chat.",
			Schema: obj(map[string]prop{
				"app":    str("Android package of the app, e.g. com.example.shop, with @10 for profile 10; not for a site in the browser", 255),
				"site":   str("Host of the page in the phone's browser, exactly as in its address, e.g. www.shop.example", 2048),
				"fields": array("login, password, code (a one-time code), or the label of another field", str("", 60), signin.MaxFields),
				"reason": str("Why, in one sentence; the owner reads it as your words", signin.MaxReason),
				"again":  {"type": "boolean", "description": "Ask the owner although values are saved, because the app refused them"},
			}, "fields", "reason"),
			Card: &CardSpec{Name: cards.SignIn, Calls: []string{"credentials_answer"}},
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					App    string   `json:"app"`
					Site   string   `json:"site"`
					Fields []string `json:"fields"`
					Reason string   `json:"reason"`
					Again  bool     `json:"again"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				t, err := d.SignIn.Request(ctx, d.signInCaller(ctx, c), signin.Request{App: in.App, Site: in.Site, Fields: in.Fields, Reason: in.Reason, Again: in.Again})
				if err != nil {
					return Result{}, err
				}
				if t.Status == signin.StatusPending && c.Unattended {
					d.releasePhone(ctx, c)
				}
				st := d.signInStatus(ctx, t)
				res, err := jsonText(st)
				if err != nil {
					return Result{}, err
				}
				data, err := json.Marshal(signInCard{
					ID: t.ID, Status: t.Status, Label: t.Label, Package: t.App, Site: t.Site, Who: t.Who, Reason: t.Reason, Fields: signin.FieldsOf(t.Asked), Changed: t.Changed,
					ExpiresAt: t.ExpiresAt, PublicKey: t.PublicKey, Link: signInLink(ctx, t.ID), Reference: st.Reference, Next: st.Next,
				})
				if err != nil {
					return Result{}, err
				}
				res.Card = &Card{Name: cards.SignIn, Data: data, Private: func(ctx context.Context) map[string]any {
					return map[string]any{CardSignIn: map[string]any{"code": d.SignIn.Code(ctx, t)}}
				}}
				return res, nil
			},
		},
		{
			Name: "credentials_wait", Scope: signInScope,
			Description: "Wait for the owner's answer to your credentials_request. Answers pending when they need longer; call it again. An unattended client gets the status at once.",
			Schema:      obj(map[string]prop{"id": str("id from credentials_request", 64), "waitMs": integer("How long to wait; default 2 minutes", 0, int(maxSignWait/time.Millisecond))}, "id"),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					ID     string `json:"id"`
					WaitMs *int   `json:"waitMs"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				wait := 2 * time.Minute
				if in.WaitMs != nil {
					wait = time.Duration(*in.WaitMs) * time.Millisecond
				}
				if c.Unattended {
					wait = 0
				}
				t, err := d.SignIn.Wait(ctx, d.signInCaller(ctx, c), in.ID, wait)
				if err != nil {
					return Result{}, err
				}
				return jsonText(d.signInStatus(ctx, t))
			},
		},
		{
			Name: "credentials_answer", Scope: signInScope, Mutates: true, Group: GroupCard,
			Description: "The sign-in card's answer, encrypted in the page for this request. Plain values are refused.",
			Schema: obj(map[string]prop{
				"id": str("", 64), "code": str("The card's answer code", 64),
				"enc": str("HPKE encapsulated key, base64url", 200), "ciphertext": str("base64url", 96<<10),
				"deny": {"type": "boolean"},
				"save": {"type": "boolean", "description": "The owner chose to keep it in Stash; otherwise it is used once"},
			}, "id", "code"),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					ID   string `json:"id"`
					Code string `json:"code"`
					signin.Sealed
					Deny bool `json:"deny"`
					Save bool `json:"save"`
				}](args)
				if err != nil {
					return Result{}, ErrArgs
				}
				if _, err := d.SignIn.Own(ctx, d.signInCaller(ctx, c), in.ID); err != nil {
					return Result{}, err
				}
				t, err := d.SignIn.Answer(ctx, in.ID, in.Code, signin.Answer{Sealed: in.Sealed, Deny: in.Deny, Save: in.Save})
				if err != nil {
					return Result{}, err
				}
				return jsonText(map[string]string{"id": t.ID, "status": t.Status})
			},
		},
		{
			Name: "device_fill_secret", Scope: signInScope, Mutates: true, Leased: true, Digest: true,
			Description: "Type one field of a sign-in into the focused field, or into the element you name. Popcan checks right before typing that the app (and who signed it) or the page's address is exactly the one the secret belongs to, and refuses otherwise; a password goes only into a field that hides it. You never see the value, and it shows as [secret] in trees and is blacked out in screenshots.",
			Schema: obj(map[string]prop{
				"reference": str("reference from credentials_request or credentials_wait", 120),
				"field":     str("login, password, code or the label you asked for", 60),
				"display":   display(),
				"element": object("The field, when it is not focused", map[string]prop{
					"text": str("", 200), "resource": str("", 200), "desc": str("", 200), "class": str("", 200), "index": integer("", 0, 1000),
				}),
			}, "reference", "field"),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					target
					Reference string `json:"reference"`
					Field     string `json:"field"`
					Element   *struct {
						Text     string `json:"text"`
						Resource string `json:"resource"`
						Desc     string `json:"desc"`
						Class    string `json:"class"`
						Index    *int   `json:"index"`
					} `json:"element"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				var el *signin.Element
				if e := in.Element; e != nil {
					el = &signin.Element{Text: e.Text, Resource: e.Resource, Desc: e.Desc, Class: e.Class, Index: e.Index}
				}
				n := d.displayFor(ctx, in.Display)
				moved, err := d.SignIn.Fill(ctx, d.signInCaller(ctx, c), in.Reference, in.Field, el, &n)
				if errors.Is(err, signin.ErrByOwner) {
					return jsonText(map[string]any{"ok": true, "field": in.Field, "typed": false, "byOwner": true, "note": byOwnerNext})
				}
				if err != nil {
					return Result{}, err
				}
				out := map[string]any{"ok": true, "field": in.Field}
				if moved {
					out["note"] = "the screen changed while typing: look before you go on"
				}
				return jsonText(out)
			},
		},
	}
}

func signInMessage(err error) (string, bool) {
	for _, known := range []error{
		signin.ErrInvalid, signin.ErrNotFound, signin.ErrClosed, signin.ErrPlain, signin.ErrFull, signin.ErrReference, signin.ErrUsed, signin.ErrStorage,
	} {
		if errors.Is(err, known) {
			return strings.TrimPrefix(err.Error(), "signin: "), true
		}
	}
	if r, ok := errors.AsType[*signin.Refusal](err); ok {
		return "nothing was typed: " + r.Why, true
	}
	return "", false
}
