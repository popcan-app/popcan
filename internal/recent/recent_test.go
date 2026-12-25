package recent_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/recent"
	"github.com/popcan-app/popcan/internal/runs"
)

type lists struct {
	chats []agent.Chat
	runs  []runs.SkillRun
	err   error
}

func after(at int64, id string, bAt int64, bID string) bool {
	return bAt < at || bAt == at && bID < id
}

func (l *lists) ListBefore(_ context.Context, at int64, id string, limit int) ([]agent.Chat, error) {
	var out []agent.Chat
	for _, c := range l.chats {
		if after(at, id, c.UpdatedAt, c.ID) && len(out) < limit {
			out = append(out, c)
		}
	}
	return out, l.err
}

func (l *lists) ListBeforeAs(_ context.Context, _ auth.Principal, at int64, id string, limit int) ([]runs.SkillRun, error) {
	var out []runs.SkillRun
	for _, r := range l.runs {
		if after(at, id, r.QueuedAt, r.ID) && len(out) < limit {
			out = append(out, r)
		}
	}
	return out, l.err
}

func full() *lists {
	l := &lists{}
	for i := 20; i > 0; i-- {
		l.chats = append(l.chats, agent.Chat{ID: fmt.Sprintf("chat_%02d", i), UpdatedAt: int64(i / 3), Status: agent.StatusIdle})
		l.runs = append(l.runs, runs.SkillRun{ID: fmt.Sprintf("run_%02d", i), QueuedAt: int64(i / 2), Status: runs.StatusDone})
	}
	return l
}

var owner = auth.Principal{Kind: "owner", Scopes: []string{"*"}}

func TestThePagesJoinIntoOneListInOrder(t *testing.T) {
	for _, limit := range []int{1, 3, 7, 39, 40, 41} {
		s := recent.New(full(), full(), nil)
		var got []recent.RecentItem
		before := ""
		for range 50 {
			p, err := s.Page(t.Context(), owner, "", before, limit)
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Items) > limit {
				t.Fatalf("limit %d: %d items", limit, len(p.Items))
			}
			got = append(got, p.Items...)
			if before = p.Next; before == "" {
				break
			}
		}
		seen := map[string]bool{}
		for i, it := range got {
			if i > 0 && it.At > got[i-1].At {
				t.Fatalf("limit %d: %s is newer than the item before it", limit, it.ID)
			}
			seen[it.ID] = true
		}
		if len(got) != 40 || len(seen) != 40 {
			t.Fatalf("limit %d: %d items, %d of them different", limit, len(got), len(seen))
		}
	}
}

func TestAKindIsAPlainFilter(t *testing.T) {
	s := recent.New(full(), full(), nil)
	for _, kind := range []string{recent.KindChat, recent.KindRun} {
		p, err := s.Page(t.Context(), owner, kind, "", 0)
		if err != nil || len(p.Items) != 20 {
			t.Fatal(kind, len(p.Items), err)
		}
		if slices.ContainsFunc(p.Items, func(i recent.RecentItem) bool { return i.Kind != kind }) {
			t.Fatal(kind)
		}
	}
}

func TestStates(t *testing.T) {
	l := &lists{
		chats: []agent.Chat{{ID: "c3", UpdatedAt: 9, Status: agent.StatusRunning}, {ID: "c2", UpdatedAt: 8, Status: agent.StatusIdle}, {ID: "c1", UpdatedAt: 7, Status: agent.StatusFailed}},
		runs:  []runs.SkillRun{{ID: "r3", QueuedAt: 6, Status: runs.StatusTimedOut}, {ID: "r2", QueuedAt: 5, Status: runs.StatusContinued}, {ID: "r1", QueuedAt: 4, Status: runs.StatusWaiting}},
	}
	waiting := func(_ context.Context, chats []string) (map[string]bool, error) {
		return map[string]bool{"c3": slices.Contains(chats, "c3")}, nil
	}
	states := func(p auth.Principal) string {
		page, err := recent.New(l, l, waiting).Page(t.Context(), p, "", "", 0)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, i := range page.Items {
			out = append(out, i.State)
		}
		return strings.Join(out, " ")
	}
	if got := states(owner); got != "waiting done failed skipped done waiting" {
		t.Fatal(got)
	}
	token := auth.Principal{Kind: "token", TokenID: "t", Scopes: []string{"agent.read", "skills.read"}}
	if got := states(token); got != "running done failed skipped done waiting" {
		t.Fatal("without inbox.read:", got)
	}
}

func TestAWrongPlaceAndAFailureAreErrors(t *testing.T) {
	s := recent.New(full(), full(), nil)
	for _, before := range []string{"x", "1", "1.", "-1.run_1", "x.run_1", "99999999999999999999.run_1"} {
		if _, err := s.Page(t.Context(), owner, "", before, 0); !errors.Is(err, recent.ErrPlace) {
			t.Errorf("%q: %v", before, err)
		}
	}
	broken := &lists{err: errors.New("disk")}
	if _, err := recent.New(broken, full(), nil).Page(t.Context(), owner, "", "", 0); err == nil {
		t.Error("chats that cannot be read are no failure")
	}
	if _, err := recent.New(full(), broken, nil).Page(t.Context(), owner, "", "", 0); err == nil {
		t.Error("runs that cannot be read are no failure")
	}
}
