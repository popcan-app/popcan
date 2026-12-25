// Package recent lists agent chats and skill runs together, newest first.
package recent

import (
	"cmp"
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/runs"
)

const (
	KindChat = "chat"
	KindRun  = "run"

	defaultLimit = 50
	maxLimit     = 100
)

var ErrPlace = errors.New("no such place in the list")

type RecentItem struct {
	Kind         string `json:"kind" enum:"chat,run"`
	ID           string `json:"id"`
	Title        string `json:"title" doc:"The title of the chat, or the function of the run as skill#name"`
	State        string `json:"state" enum:"queued,running,waiting,done,failed,cancelled,skipped" doc:"waiting is for the owner"`
	At           int64  `json:"at" doc:"When the chat last changed or the run was queued"`
	By           string `json:"by,omitempty" doc:"The client that opened the chat, or who started the run"`
	TaskID       string `json:"taskId,omitempty"`
	Event        string `json:"event,omitempty" doc:"The kind of event that started it"`
	FromVisitors bool   `json:"fromVisitors,omitempty"`
}

type RecentPage struct {
	Items []RecentItem `json:"items"`
	Next  string       `json:"next,omitempty" doc:"The place to go on from; missing at the end"`
}

type Chats interface {
	ListBefore(ctx context.Context, at int64, id string, limit int) ([]agent.Chat, error)
}

type Runs interface {
	ListBeforeAs(ctx context.Context, p auth.Principal, at int64, id string, limit int) ([]runs.SkillRun, error)
}

// Waiting says which chats wait for the owner.
type Waiting func(ctx context.Context, chats []string) (map[string]bool, error)

type Service struct {
	chats   Chats
	runs    Runs
	waiting Waiting
}

func New(chats Chats, runs Runs, waiting Waiting) *Service {
	return &Service{chats: chats, runs: runs, waiting: waiting}
}

func placeOf(before string) (int64, string, error) {
	if before == "" {
		return math.MaxInt64, "", nil
	}
	at, id, ok := strings.Cut(before, ".")
	n, err := strconv.ParseInt(at, 10, 64)
	if !ok || err != nil || n < 0 || id == "" {
		return 0, "", ErrPlace
	}
	return n, id, nil
}

func runState(status string) string {
	switch status {
	case runs.StatusTimedOut:
		return "skipped"
	case runs.StatusContinued:
		return "done"
	}
	return status
}

func chatState(status string, waits bool) string {
	switch {
	case waits:
		return "waiting"
	case status == agent.StatusIdle:
		return "done"
	}
	return status
}

func (s *Service) Page(ctx context.Context, p auth.Principal, kind, before string, limit int) (RecentPage, error) {
	if limit <= 0 || limit > maxLimit {
		limit = defaultLimit
	}
	at, id, err := placeOf(before)
	if err != nil {
		return RecentPage{}, err
	}
	items := []RecentItem{}
	if kind != KindRun && p.Can("agent.read") {
		chats, err := s.chats.ListBefore(ctx, at, id, limit+1)
		if err != nil {
			return RecentPage{}, err
		}
		waits := map[string]bool{}
		if s.waiting != nil && p.Can("inbox.read") {
			ids := make([]string, 0, len(chats))
			for _, c := range chats {
				ids = append(ids, c.ID)
			}
			if waits, err = s.waiting(ctx, ids); err != nil {
				return RecentPage{}, err
			}
		}
		for _, c := range chats {
			items = append(items, RecentItem{Kind: KindChat, ID: c.ID, Title: c.Title, State: chatState(c.Status, waits[c.ID]), At: c.UpdatedAt, By: c.Client, TaskID: c.TaskID, Event: c.Event})
		}
	}
	if kind != KindChat && p.Can("skills.read") {
		list, err := s.runs.ListBeforeAs(ctx, p, at, id, limit+1)
		if err != nil {
			return RecentPage{}, err
		}
		for _, r := range list {
			items = append(items, RecentItem{Kind: KindRun, ID: r.ID, Title: r.Ref, State: runState(r.Status), At: r.QueuedAt, By: r.Caller, TaskID: r.TaskID, Event: r.Event, FromVisitors: r.FromVisitors})
		}
	}
	slices.SortFunc(items, func(a, b RecentItem) int {
		return cmp.Or(cmp.Compare(b.At, a.At), cmp.Compare(b.ID, a.ID))
	})
	out := RecentPage{Items: items}
	if len(items) > limit {
		out.Items = items[:limit]
		last := out.Items[limit-1]
		out.Next = strconv.FormatInt(last.At, 10) + "." + last.ID
	}
	return out, nil
}

func Register(s *api.Server, svc *Service) {
	api.Register(s, api.Scoped(huma.Operation{OperationID: "tasks-recent", Method: http.MethodGet, Path: "/api/v1/tasks-recent", Summary: "Agent chats and skill runs in one list, newest first", Description: "A token sees the chats with agent.read and the runs it started with skills.read.", Tags: []string{"Tasks"}}, "tasks.read"),
		func(ctx context.Context, in *struct {
			Kind   string `query:"kind" enum:"chat,run"`
			Before string `query:"before" maxLength:"80" doc:"next of the page before"`
			Limit  int    `query:"limit" minimum:"0" maximum:"100"`
		},
		) (*struct{ Body RecentPage }, error) {
			p, _ := api.PrincipalFrom(ctx)
			page, err := svc.Page(ctx, p, in.Kind, in.Before, in.Limit)
			switch {
			case errors.Is(err, ErrPlace):
				return nil, huma.Error422UnprocessableEntity(err.Error())
			case err != nil:
				return nil, api.Fail(err, "the list could not be read")
			}
			return &struct{ Body RecentPage }{Body: page}, nil
		})
}
