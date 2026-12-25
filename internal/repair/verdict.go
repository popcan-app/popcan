package repair

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrNoRepair = errors.New("repair: this chat repairs nothing now")
	ErrVerdict  = errors.New("repair: the verdict is not valid")
)

const (
	MaxVerdict  = 4 << 10
	maxCause    = 600
	maxVerdictF = 1200
)

var Verdicts = []string{"fixed", "unfixed", "upstream", "needs-owner"}

// Verdict is what the agent says it found. It is shown to the owner and never decides the status of the repair.
type Verdict struct {
	Verdict  string `json:"verdict" enum:"fixed,unfixed,upstream,needs-owner"`
	Cause    string `json:"cause" maxLength:"600"`
	Evidence string `json:"evidence,omitempty" maxLength:"1200"`
	Tried    string `json:"tried,omitempty" maxLength:"1200"`
	Next     string `json:"next,omitempty" maxLength:"1200"`
}

func (v Verdict) clean() (Verdict, error) {
	v.Cause = textcap.Clean(strings.TrimSpace(v.Cause), maxCause)
	v.Evidence = textcap.Clean(strings.TrimSpace(v.Evidence), maxVerdictF)
	v.Tried = textcap.Clean(strings.TrimSpace(v.Tried), maxVerdictF)
	v.Next = textcap.Clean(strings.TrimSpace(v.Next), maxVerdictF)
	if !slices.Contains(Verdicts, v.Verdict) || v.Cause == "" {
		return Verdict{}, ErrVerdict
	}
	return v, nil
}

// encode fits the verdict in MaxVerdict bytes, cutting the longest of its free texts first.
func (v Verdict) encode() (string, error) {
	for range 64 {
		b, err := json.Marshal(v)
		if err != nil {
			return "", ErrVerdict
		}
		if len(b) <= MaxVerdict {
			return string(b), nil
		}
		longest := slices.MaxFunc([]*string{&v.Cause, &v.Evidence, &v.Tried, &v.Next}, func(a, b *string) int { return len(*a) - len(*b) })
		r := []rune(*longest)
		*longest = string(r[:len(r)*3/4])
	}
	return "", ErrVerdict
}

func verdictOf(s string) *Verdict {
	if s == "" {
		return nil
	}
	var v Verdict
	if json.Unmarshal([]byte(s), &v) != nil {
		return nil
	}
	return &v
}

// Verdict records the verdict of the repair the chat makes; the last one counts.
func (s *Service) Verdict(ctx context.Context, chat string, v Verdict) error {
	v, err := v.clean()
	if err != nil {
		return err
	}
	text, err := v.encode()
	if err != nil {
		return err
	}
	s.mu.Lock()
	id := s.chats[chat]
	s.mu.Unlock()
	if chat == "" || id == "" {
		return ErrNoRepair
	}
	n, err := s.d.Q.SetRepairVerdict(ctx, db.SetRepairVerdictParams{Verdict: text, ID: id})
	if err != nil || n != 1 {
		return ErrNoRepair
	}
	return nil
}

// Earlier are the last finished repairs of a function before a run, newest first, with what their agents said.
func (s *Service) Earlier(ctx context.Context, ref string) []RepairItem {
	rows, err := s.d.Q.EarlierRepairs(ctx, db.EarlierRepairsParams{Ref: ref, Limit: maxEarlier})
	if err != nil {
		return nil
	}
	var out []RepairItem
	for _, r := range rows {
		out = append(out, itemOf(r))
	}
	return out
}

// ByChat is the repair a chat makes or made, with its skill; the status is the server's own.
func (s *Service) ByChat(ctx context.Context, chat string) (RepairItem, string, error) {
	if chat == "" {
		return RepairItem{}, "", ErrNoRepair
	}
	s.mu.Lock()
	id := s.chats[chat]
	s.mu.Unlock()
	var (
		row db.Repair
		err error
	)
	if id != "" {
		row, err = s.d.Q.GetRepair(ctx, id)
	} else {
		row, err = s.d.Q.RepairByChat(ctx, chat)
	}
	if err != nil {
		return RepairItem{}, "", ErrNoRepair
	}
	return itemOf(row), row.Skill, nil
}
