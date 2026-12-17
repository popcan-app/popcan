package skills

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/schedule"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

// Landed says who changed files of tasks/ on main. Nobody in particular did when By is empty: a revert, for one.
type Landed struct {
	By       Maker
	Accepted bool
	// Tasks are the folders under tasks/ that changed.
	Tasks []string
}

// Maker is who wrote a change: owner, agent or token, with the token's id.
type Maker struct {
	Kind  string `json:"kind,omitempty"`
	ID    string `json:"id,omitempty"`
	Label string `json:"label,omitempty"`
}

func makerOf(c Caller, label string) Maker {
	switch {
	case c.owner():
		return Maker{Kind: "owner"}
	case c.Kind == "token":
		return Maker{Kind: "token", ID: c.ID, Label: label}
	}
	return Maker{Kind: "agent", ID: c.ID, Label: label}
}

// OnTasksLanded runs after a change of tasks/ got to main, with no lock held.
func (s *Service) OnTasksLanded(f func(ctx context.Context, l Landed)) {
	s.mu.Lock()
	s.onTasks = f
	s.mu.Unlock()
}

func taskSlug(p string) (string, bool) {
	segs := strings.Split(p, "/")
	if len(segs) != 3 || segs[0] != workspace.Tasks || segs[2] != workspace.TaskFile {
		return "", false
	}
	return segs[1], true
}

func (s *Service) tasksLanded(ctx context.Context, by Maker, accepted bool, paths []string) {
	var slugs []string
	for _, p := range paths {
		if slug, ok := taskSlug(p); ok {
			slugs = append(slugs, slug)
		}
	}
	s.mu.RLock()
	f := s.onTasks
	s.mu.RUnlock()
	if len(slugs) > 0 && f != nil {
		f(context.WithoutCancel(ctx), Landed{By: by, Accepted: accepted, Tasks: slugs})
	}
}

// TaskFiles are the TASK.md files on main by the name of their folder.
func (s *Service) TaskFiles() (map[string]string, error) { return s.repo.taskFiles() }

// PutTaskFile replaces one TASK.md on main, or removes its folder when text is empty. was is what the caller believes is there.
func (s *Service) PutTaskFile(slug, was, text, author string) error {
	return s.repo.putTaskFile(slug, was, text, author)
}

func (r *Repo) taskFiles() (map[string]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]string{}
	c, err := r.head()
	if err != nil || c == nil {
		return out, err
	}
	t, err := r.tree(c.TreeHash)
	if err != nil {
		return nil, err
	}
	for p, b := range t {
		slug, ok := taskSlug(p)
		if !ok {
			continue
		}
		if out[slug], err = r.blob(b); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Repo) putTaskFile(slug, was, text, author string) error {
	if !ValidSlug(slug) || len(text) > workspace.MaxTaskBytes {
		return ErrInvalid
	}
	dir := workspace.Tasks + "/" + slug + "/"
	at := dir + workspace.TaskFile
	msg := "Update the task " + slug
	switch {
	case was == "":
		msg = "Add the task " + slug
	case text == "":
		msg = "Delete the task " + slug
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := r.change("task", msg, author, func(t workspace.Tree) error {
		now := ""
		if b, ok := t[at]; ok {
			var err error
			if now, err = r.blob(b); err != nil {
				return err
			}
		}
		if now != was {
			return ErrChanged
		}
		if text == "" {
			maps.DeleteFunc(t, func(p string, _ workspace.Blob) bool { return strings.HasPrefix(p, dir) })
			return nil
		}
		b, err := r.putBlob(text)
		if err != nil {
			return err
		}
		t[at] = b
		return nil
	})
	return err
}

// landedTasks reads the prompt tasks a landing writes.
func (s *Service) landedTasks(l Landing) (map[string]workspace.PromptTask, error) {
	out := map[string]workspace.PromptTask{}
	for _, p := range l.Paths {
		if _, ok := taskSlug(p); !ok {
			continue
		}
		src, ok, err := s.repo.TreeText(l.To, p)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if t, err := workspace.ParseTask(src); err == nil {
			out[p] = t
		}
	}
	return out, nil
}

// taskLimits are the schedules only the owner may write.
func taskLimits(all map[string]workspace.PromptTask) []CodeProblem {
	var out []scripthost.Problem
	for _, p := range slices.Sorted(maps.Keys(all)) {
		if c, err := schedule.ParseCron(all[p].Cron); err == nil && c.Gap() < schedule.MinAgentGap {
			out = append(out, scripthost.Problem{File: p, Line: 1, Column: 1, Severity: scripthost.SeverityError, Message: "an agent's task may not run more often than every 15 minutes"})
		}
	}
	return numbered(out)
}

func hookReasons(all map[string]workspace.PromptTask) []string {
	var out []string
	for _, p := range slices.Sorted(maps.Keys(all)) {
		if h := all[p].Hook; h != nil {
			out = append(out, p+" starts an agent on "+h.Text()+" and gives it the text")
		}
	}
	return out
}
