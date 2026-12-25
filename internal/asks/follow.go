package asks

import (
	"context"
	"encoding/json"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/store/db"
)

// follow is what a stored request needs to be decided again after the owner changed an answer.
type follow struct {
	Apps  []string `json:"apps,omitempty"`
	Acts  []Act    `json:"acts,omitempty"`
	Owner bool     `json:"owner,omitempty"`
}

func followed(c Caller, r Request) string {
	if r.Kind == KindQuestion || c.Own {
		return ""
	}
	acts := r.Acts
	if r.Kind == KindPay {
		acts = append([]Act{Pay}, acts...)
	}
	return jsonOf(follow{Apps: r.Apps, Acts: acts, Owner: c.steered})
}

// Follow settles the open requests that the owner's changed answers about agents decide now. Nothing is granted by
// that: whatever goes on after it asks again and meets the same answers. While agents are paused everything stays open.
func (s *Service) Follow(ctx context.Context) {
	if !s.d.Policy(ctx).Working {
		return
	}
	rows, err := s.d.Q.AskPendingAll(ctx)
	if err != nil {
		return
	}
	for _, r := range rows {
		var f follow
		if r.Follows == "" || json.Unmarshal([]byte(r.Follows), &f) != nil {
			continue
		}
		status := ""
		switch level, _ := s.decide(ctx, f.Apps, f.Acts); {
		case level == agentpolicy.Refuse:
			status = StatusDenied
		case level == agentpolicy.Go && !f.Owner:
			status = StatusAllowed
		default:
			continue
		}
		s.policy.Lock()
		ok := true
		if status == StatusAllowed && r.Kind == KindPay {
			ok, err = s.affordable(ctx, Request{Kind: KindPay, Amount: r.Amount, Known: r.Known == 1, Currency: r.Currency}, s.d.Now())
			ok = ok && err == nil
		}
		ok = ok && s.close(ctx, r, status, false)
		s.policy.Unlock()
		if ok {
			verb := "agent-policy-allowed"
			if status == StatusDenied {
				verb = "agent-policy-refused"
			}
			s.audit(ctx, r.Caller, verb, r.ID)
			a := askOf(r)
			a.Status = status
			s.publish(context.WithoutCancel(ctx), a)
		}
	}
}

// close ends an open request by the owner's answers about agents. The Inbox goes first, so a tap of the owner at the
// same moment wins or loses as a whole.
func (s *Service) close(ctx context.Context, r db.OwnerAsk, status string, told bool) bool {
	ctx = context.WithoutCancel(ctx)
	if s.d.Inbox.Close(inbox.In(ctx, inbox.InSetting), r.Item, status) != nil {
		return false
	}
	n, err := s.d.Q.AskFollow(ctx, db.AskFollowParams{Status: status, Told: b2i(told), Now: s.d.Now().Unix(), ID: r.ID})
	if err != nil || n != 1 {
		return false
	}
	if told {
		s.wakeUp(r.ID)
	}
	return true
}
