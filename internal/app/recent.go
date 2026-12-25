package app

import (
	"cmp"
	"context"
	"slices"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	recentShown = 8
	recentRead  = 30
)

func phoneState(d fleet.Device) string {
	switch d.State {
	case devices.Running:
		if d.Connected {
			return "on"
		}
		if d.Booting {
			return "starting"
		}
		return "failed"
	case devices.Starting:
		return "starting"
	case devices.Failed:
		return "failed"
	}
	return "off"
}

func lowSpace(total, free int64, percent int) bool {
	return total > 0 && percent > 0 && (total-free)*100/total >= int64(percent)
}

// newVersions is how many apps have an update, by what the sources said last.
func (a *App) newVersions() int {
	if a.appUpdates == nil || a.PlayUpdates == nil {
		return 0
	}
	return len(allUpdates{a.appUpdates, a.PlayUpdates}.Updates())
}

// recentTasks fills in the owner's list of tasks. Titles say what the owner does, so no token gets them here.
func (a *App) recentTasks(ctx context.Context, s *shell.Status) {
	if p, ok := api.PrincipalFrom(ctx); !ok || p.Kind != "owner" || a.Agents.Agent == nil {
		return
	}
	failed := false
	chats, err := a.Agents.Agent.List(ctx, recentRead)
	if err != nil {
		failed = true
		a.Log.Warn("chats for the sidebar were not read", "error", err)
	}
	rows, err := a.recentRuns(ctx)
	if err != nil {
		failed = true
		a.Log.Warn("runs for the sidebar were not read", "error", err)
	}
	asked, err := a.Store.Q.InboxPendingWork(ctx)
	if err != nil {
		a.Log.Warn("questions for the sidebar were not read", "error", err)
	}
	names := map[string]string{}
	if tasks, err := a.Store.Q.ListTasks(ctx); err == nil {
		for _, t := range tasks {
			names[t.ID] = t.Name
		}
	}
	s.TasksFailed = failed
	s.Tasks = latest(append(chatRows(chats, asked), runRows(rows, asked, names)...), recentShown)
}

// recentRuns are the latest runs, and those that still go on however old they are.
func (a *App) recentRuns(ctx context.Context) ([]db.RecentRunsRow, error) {
	rows, err := a.Store.Q.RecentRuns(ctx, recentRead)
	if err != nil {
		return nil, err
	}
	ongoing, err := a.Store.Q.OngoingRuns(ctx, recentRead)
	if err != nil {
		return rows, err
	}
	for _, o := range ongoing {
		if !slices.ContainsFunc(rows, func(r db.RecentRunsRow) bool { return r.ID == o.ID }) {
			rows = append(rows, db.RecentRunsRow(o))
		}
	}
	return rows, nil
}

func chatRows(chats []agent.Chat, asked []db.InboxPendingWorkRow) []shell.RecentTask {
	out := make([]shell.RecentTask, 0, len(chats))
	for _, c := range chats {
		t := shell.RecentTask{ID: c.ID, Kind: "chat", Title: c.Title, State: "done", At: c.UpdatedAt}
		switch {
		case slices.ContainsFunc(asked, func(x db.InboxPendingWorkRow) bool { return x.Chat == c.ID }):
			t.State = "waiting"
		case c.Status == agent.StatusRunning:
			t.State = "live"
		case c.Status == agent.StatusFailed:
			t.State = "failed"
		}
		out = append(out, t)
	}
	return out
}

func runRows(rows []db.RecentRunsRow, asked []db.InboxPendingWorkRow, names map[string]string) []shell.RecentTask {
	out := make([]shell.RecentTask, 0, len(rows))
	for _, r := range rows {
		t := shell.RecentTask{
			ID: r.ID, Kind: "run", Title: cmp.Or(names[r.TaskID], r.Ref), At: max(r.QueuedAt, r.StartedAt, r.FinishedAt), Skill: r.Skill,
		}
		if _, there := names[r.TaskID]; there {
			t.Task = r.TaskID
		}
		switch r.Status {
		case runs.StatusQueued:
			t.State = "queued"
		case runs.StatusRunning:
			t.State = "live"
			if r.TaskID != "" && slices.ContainsFunc(asked, func(x db.InboxPendingWorkRow) bool { return x.TaskID == r.TaskID }) {
				t.State = "waiting"
			}
		case runs.StatusWaiting:
			t.State = "waiting"
		case runs.StatusDone:
			t.State = "done"
		case runs.StatusCancelled:
			t.State = "stopped"
		default:
			t.State = "failed"
		}
		out = append(out, t)
	}
	return out
}

func goesOn(t shell.RecentTask) bool {
	return t.State == "live" || t.State == "waiting" || t.State == "queued"
}

// latest keeps the newest n rows, but drops a finished one before one that still goes on.
func latest(all []shell.RecentTask, n int) []shell.RecentTask {
	newest := func(x, y shell.RecentTask) int { return cmp.Or(cmp.Compare(y.At, x.At), cmp.Compare(y.ID, x.ID)) }
	slices.SortFunc(all, func(x, y shell.RecentTask) int {
		if goesOn(x) != goesOn(y) {
			if goesOn(x) {
				return -1
			}
			return 1
		}
		return newest(x, y)
	})
	all = all[:min(n, len(all))]
	slices.SortFunc(all, newest)
	return all
}
