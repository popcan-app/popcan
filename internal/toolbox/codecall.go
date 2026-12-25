package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/calls"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/work"
)

// ErrCallWait refuses a wait for a call outside a sign-in the owner took part in.
var ErrCallWait = errors.New("a wait for a call needs a credentials_request of this chat that the owner answered in the last 30 minutes; one that Stash answered does not count, so ask with again set to true")

func codeCallTool(d Deps) Tool {
	return Tool{
		Name: "codes_call", Scope: codesScope, Leased: true, Mutates: true,
		Description: "When a site or app sends its sign-in code by a phone call: let the owner's line wait for that call for 10 minutes. Only inside a sign-in the owner answered; signIn is its id. Call this first, then give the site the number you get back, then call codes_wait with channel call. mode number: the code is the last digits of the number that calls, and nobody answers; voice: a voice says it, and the owner listens and types it; unknown: either. With mode number the code you get is the whole number: the site asks for its last digits.",
		Schema: obj(map[string]prop{
			"signIn": str("id from credentials_request", 64),
			"mode":   enum("Where the code is", string(wire.WaitNumber), string(wire.WaitVoice), string(wire.WaitUnknown)),
			"line":   str("Id of the owner's line, when more than one takes calls", 64),
			"from":   str("The number that will call, when the site shows it", 64),
		}, "signIn", "mode"),
		Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
			in, err := decode[struct {
				SignIn string `json:"signIn"`
				Mode   string `json:"mode"`
				Line   string `json:"line"`
				From   string `json:"from"`
			}](args)
			if err != nil {
				return Result{}, err
			}
			w, ok := work.From(ctx)
			if !ok || c.Kind == "token" || c.Client != "" || d.CodeAccess == nil || !d.CodeAccess(ctx, c).Any() {
				return Result{}, signals.ErrDenied
			}
			t, err := d.SignIn.Approved(ctx, d.signInCaller(ctx, c), in.SignIn)
			if errors.Is(err, signin.ErrNotFound) {
				return Result{}, ErrCallWait
			}
			if err != nil {
				return Result{}, err
			}
			got, number, err := d.Calls.WaitForTask(ctx, calls.WaitInput{Line: in.Line, Mode: in.Mode, From: in.From}, calls.ForTask{Work: w.ID, App: t.App, Site: t.Label, Chat: chatref.Chat(ctx), Title: w.Label})
			if err != nil {
				return Result{}, err
			}
			out := map[string]any{
				"id": got.ID, "number": number, "until": time.UnixMilli(got.Until).UTC().Format(time.RFC3339),
				"next": "Give the site this number, then call codes_wait with channel call.",
			}
			if number == "" {
				delete(out, "number")
				out["next"] = "This line is an extension of the owner's own phone server and has no outside number that Popcan knows. Give the site no number of your own making: use one the site already has or ask the owner which outside number rings here, then call codes_wait with channel call."
			}
			return jsonText(out)
		},
	}
}
