package repair

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

// MaxWeeks is how far back a report goes: repairs are kept for 30 days.
const MaxWeeks = 5

// SkillWeek is how one skill did in one week.
type SkillWeek struct {
	Week            string `json:"week" doc:"The Monday the week starts on, YYYY-MM-DD"`
	Skill           string `json:"skill"`
	Runs            int    `json:"runs" doc:"Runs that ended well or failed, without drafts, resumed runs and visitors"`
	Breaks          int    `json:"breaks" doc:"Failures a repair is for: no outages, and nothing only the owner can solve"`
	InFront         int    `json:"inFront" doc:"Breaks while another app or a system dialog was on the screen; a dialog of the app itself is not recognised"`
	Repairs         int    `json:"repairs" doc:"Repairs an agent finished"`
	Held            int    `json:"held" doc:"Repairs that worked and did not break again so far"`
	CameBack        int    `json:"cameBack" doc:"Repairs that worked, then failed the same way"`
	TokensPerRepair int64  `json:"tokensPerRepair" doc:"The average over the repairs whose chat is still kept"`
}

func monday(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day()-(int(t.Weekday())+6)%7, 0, 0, 0, 0, t.Location())
}

// Tally counts runs and repairs of the last weeks, this one included, from what is still kept.
func (s *Service) Tally(ctx context.Context, weeks int) ([]SkillWeek, error) {
	if weeks <= 0 || weeks > MaxWeeks {
		weeks = MaxWeeks
	}
	from := monday(s.d.Now()).AddDate(0, 0, -7*(weeks-1)).Unix()
	type key struct{ week, skill string }
	type spent struct{ tokens, chats int64 }
	rows, used := map[key]*SkillWeek{}, map[key]spent{}
	at := func(sec int64, skill string) (*SkillWeek, key) {
		k := key{monday(time.Unix(sec, 0).In(s.d.Now().Location())).Format(time.DateOnly), skill}
		if rows[k] == nil {
			rows[k] = &SkillWeek{Week: k.week, Skill: skill}
		}
		return rows[k], k
	}
	apps := map[string]string{}
	bound, err := s.d.Q.ListSkillApps(ctx)
	if err != nil {
		return nil, err
	}
	for _, b := range bound {
		apps[b.Slug] = b.Package
	}
	ran, err := s.d.Q.RunsForReport(ctx, from)
	if err != nil {
		return nil, err
	}
	for _, r := range ran {
		w, _ := at(r.QueuedAt, r.Skill)
		w.Runs++
		var f skills.Failure
		if r.Status != runs.StatusFailed || r.Failure == "" || json.Unmarshal([]byte(r.Failure), &f) != nil {
			continue
		}
		if Classify(runs.SkillRun{Status: r.Status, Failure: &f}) != skills.ClassBreak {
			continue
		}
		w.Breaks++
		if inFront(f, apps[r.Skill]) {
			w.InFront++
		}
	}
	reps, err := s.d.Q.RepairsForReport(ctx, from)
	if err != nil {
		return nil, err
	}
	for _, r := range reps {
		w, k := at(r.CreatedAt, r.Skill)
		w.Repairs++
		switch {
		case r.RegressedAt > 0:
			w.CameBack++
		case r.Status == StatusFixed:
			w.Held++
		}
		if r.Tokens > 0 {
			u := used[k]
			used[k] = spent{u.tokens + r.Tokens, u.chats + 1}
		}
	}
	out := make([]SkillWeek, 0, len(rows))
	for k, w := range rows {
		if u := used[k]; u.chats > 0 {
			w.TokensPerRepair = u.tokens / u.chats
		}
		out = append(out, *w)
	}
	slices.SortFunc(out, func(a, b SkillWeek) int {
		return cmp.Or(cmp.Compare(b.Week, a.Week), cmp.Compare(b.Breaks, a.Breaks), cmp.Compare(a.Skill, b.Skill))
	})
	return out, nil
}

// inFront is a check of the screen that failed while the screen belonged to another app than the one the check or the skill is about.
func inFront(f skills.Failure, app string) bool {
	var seen struct{ Package, Screen string }
	if json.Unmarshal(f.Observed, &seen) != nil {
		return false
	}
	var want string
	switch f.Kind {
	case scripthost.FailApp:
		_ = json.Unmarshal(f.Expected, &want)
	case scripthost.FailUI:
		var ui struct{ Package string }
		_ = json.Unmarshal(f.Expected, &ui)
		want = cmp.Or(ui.Package, app)
	}
	top := cmp.Or(seen.Package, seen.Screen)
	return want != "" && top != "" && top != want
}
