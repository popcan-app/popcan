package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/cards"
	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/textcap"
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

// RepairState is a repair as the server keeps it: Status is the server's own, Verdict only what the agent said.
type RepairState struct {
	ID          string         `json:"id"`
	Skill       string         `json:"skill"`
	Ref         string         `json:"ref"`
	Run         string         `json:"run"`
	Status      string         `json:"status"`
	Verdict     *RepairVerdict `json:"verdict,omitempty"`
	CreatedAt   int64          `json:"createdAt"`
	FinishedAt  int64          `json:"finishedAt,omitempty"`
	RegressedAt int64          `json:"regressedAt,omitempty"`
	// Check is what the owner should look at in the fix: checks it loosened and rights it added.
	Check []string `json:"check,omitempty"`
}

type Repairs interface {
	Verdict(ctx context.Context, chat string, v RepairVerdict) error
	// State is the repair the chat makes or made; ErrNoRepair when it made none.
	State(ctx context.Context, chat string) (RepairState, error)
	// Earlier are the last finished repairs of a function, newest first.
	Earlier(ctx context.Context, ref string) []RepairState
	// Report counts runs, breaks and repairs by week and skill, as JSON.
	Report(ctx context.Context, weeks int) (json.RawMessage, error)
}

// ownAgent says whether the caller is the owner or the built-in agent in a chat of the owner's.
func (c Caller) ownAgent() bool { return c.Kind == "owner" || c.Kind == "agent" && c.Client == "" }

// maxEarlierRepairs leaves most of an answer to the failure itself.
const maxEarlierRepairs = 2 << 10

// withEarlier puts what earlier repairs of the function found in front of a failure bundle, shortened.
func (d Deps) withEarlier(ctx context.Context, c Caller, ref string, bundle []byte) []byte {
	if d.Repairs == nil || !c.ownAgent() || len(bundle) < 3 || bundle[0] != '{' {
		return bundle
	}
	list := d.Repairs.Earlier(ctx, ref)
	for i, r := range list {
		if r.Verdict != nil {
			v := *r.Verdict
			for _, f := range []*string{&v.Cause, &v.Evidence, &v.Tried, &v.Next} {
				*f = textcap.Line(*f, 200)
			}
			list[i].Verdict = &v
		}
	}
	before, err := json.Marshal(list)
	for err == nil && len(before) > maxEarlierRepairs {
		list = list[:len(list)-1]
		before, err = json.Marshal(list)
	}
	if err != nil || len(list) == 0 {
		return bundle
	}
	return slices.Concat([]byte(`{"earlierRepairs":`), before, []byte(","), bundle[1:])
}

const (
	maxVerdictText = 1200
	RepairCard     = "repair_card"
)

type repairCardView struct {
	RepairState
	Link   string `json:"link,omitempty"`
	ReadAt int64  `json:"readAt"`
}

func (d Deps) repairCard(ctx context.Context, res Result, chat string) Result {
	st, err := d.Repairs.State(ctx, chat)
	if err != nil {
		return res
	}
	origin, _ := ctx.Value(originKey{}).(string)
	v := repairCardView{RepairState: st, ReadAt: time.Now().Unix()}
	if st.Skill != "" {
		v.Link = origin + skillsPath + st.Skill
	}
	data, err := json.Marshal(map[string]any{"text": res.Text, "card": v})
	if err != nil {
		return res
	}
	res.Card = &Card{Name: cards.Repair, Data: data}
	return res
}

func repairTools(d Deps) []Tool {
	spec := &CardSpec{Name: cards.Repair, Calls: []string{RepairCard}}
	return []Tool{{
		Name: "runs_report", Scope: "skills.read", Group: GroupSkill, NoClients: true,
		Description: "How the owner's skills did, by week and skill: runs, breaks (failures an agent has to look at, not outages), inFront (breaks with another app or a system dialog on the screen), repairs by an agent, held (fixed and not broken again so far), cameBack (fixed, then broke the same way) and tokensPerRepair. It counts only runs and repairs that are still kept. For the owner's own chats.",
		Schema:      obj(map[string]prop{"weeks": integer("How many weeks back, this one included; 5 by default", 1, 5)}),
		Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
			in, err := decode[struct {
				Weeks int `json:"weeks"`
			}](args)
			if err != nil {
				return Result{}, err
			}
			if !c.ownAgent() {
				return Result{}, ErrDenied
			}
			out, err := d.Repairs.Report(ctx, in.Weeks)
			return Result{Text: string(out)}, err
		},
	}, {
		Name: "repair_verdict", Scope: draftScope,
		Description: "Only in a chat that repairs a failed run: say what you found before you finish. verdict is fixed, unfixed, upstream (the app or the site changed or is down and no code change helps) or needs-owner (only the owner can clear it). cause is one sentence; evidence, tried and next are short. The owner reads it on the repair's Inbox card. It never changes whether the repair counts as fixed: the server decides that from the new version and the resumed run.",
		Schema: obj(map[string]prop{
			"verdict":  enum("What you found", "fixed", "unfixed", "upstream", "needs-owner"),
			"cause":    str("Why the run failed, in one sentence", 600),
			"evidence": str("What showed it: a screen, a request, a log line", maxVerdictText),
			"tried":    str("What you changed or tried", maxVerdictText),
			"next":     str("What should happen next, if anything", maxVerdictText),
		}, "verdict", "cause"),
		Card: spec,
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
			return d.repairCard(ctx, Result{Text: "Recorded. The owner sees it with the repair."}, chat), nil
		},
	}, {
		Name: RepairCard, Scope: "skills.read", Group: GroupCard, Card: spec,
		Description: "The repair this chat made, as the server keeps it: its status, the agent's verdict and whether the fix broke again. For the repair card.",
		Schema:      obj(nil),
		Call: func(ctx context.Context, _ Caller, _ json.RawMessage) (Result, error) {
			chat := chatref.Chat(ctx)
			st, err := d.Repairs.State(ctx, chat)
			if chat == "" || err != nil {
				return Result{}, ErrNoRepair
			}
			res, err := jsonText(st)
			if err != nil {
				return Result{}, err
			}
			return d.repairCard(ctx, res, chat), nil
		},
	}}
}
