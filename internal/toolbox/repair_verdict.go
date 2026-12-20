package toolbox

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/popcan-app/popcan/internal/chatref"
)

var ErrNoRepair = errors.New("toolbox: this chat repairs nothing now")

// RepairVerdict is what a repair's agent found; it is shown to the owner and never decides whether the repair worked.
type RepairVerdict struct {
	Verdict  string `json:"verdict"`
	Cause    string `json:"cause"`
	Evidence string `json:"evidence,omitempty"`
	Tried    string `json:"tried,omitempty"`
	Next     string `json:"next,omitempty"`
}

type Repairs interface {
	Verdict(ctx context.Context, chat string, v RepairVerdict) error
}

const maxVerdictText = 1200

func repairTools(d Deps) []Tool {
	return []Tool{{
		Name: "repair_verdict", Scope: draftScope,
		Description: "Only in a chat that repairs a failed run: say what you found before you finish. verdict is fixed, unfixed, upstream (the app or the site changed or is down and no code change helps) or needs-owner (only the owner can clear it). cause is one sentence; evidence, tried and next are short. The owner reads it on the repair's Inbox card. It never changes whether the repair counts as fixed: the server decides that from the new version and the resumed run.",
		Schema: obj(map[string]prop{
			"verdict":  enum("What you found", "fixed", "unfixed", "upstream", "needs-owner"),
			"cause":    str("Why the run failed, in one sentence", 600),
			"evidence": str("What showed it: a screen, a request, a log line", maxVerdictText),
			"tried":    str("What you changed or tried", maxVerdictText),
			"next":     str("What should happen next, if anything", maxVerdictText),
		}, "verdict", "cause"),
		Call: func(ctx context.Context, _ Caller, args json.RawMessage) (Result, error) {
			in, err := decode[RepairVerdict](args)
			if err != nil {
				return Result{}, err
			}
			chat := chatref.Chat(ctx)
			if chat == "" {
				return Result{}, ErrNoRepair
			}
			if err := d.Repairs.Verdict(ctx, chat, in); err != nil {
				return Result{}, err
			}
			return Result{Text: "Recorded. The owner sees it with the repair."}, nil
		},
	}}
}
