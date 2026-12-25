package tasks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/workspace"
)

// Files are the TASK.md files on main of the skills repository, by the name of their folder.
type Files interface {
	TaskFiles() (map[string]string, error)
	// PutTaskFile replaces was with text, where an empty text is no file. It fails when the file is not was any more.
	PutTaskFile(slug, was, text, author string) error
}

const (
	// UnknownAgent is who a file belongs to when nobody knows who wrote it.
	UnknownAgent = "agent:builtin"
	ownerAuthor  = "Owner"
)

// SetFiles keeps every prompt task as a file too. Call it before the service is used.
func (s *Service) SetFiles(f Files) { s.files = f }

// Author is who changed files of tasks/ on main.
type Author struct {
	// Kind is owner, agent or token.
	Kind  string
	ID    string
	Label string
	// Accepted says that the owner read the change and took it.
	Accepted bool
	Slugs    []string
}

func (a Author) saver() saver {
	label := textcap.Line(a.Label, 120)
	if a.Kind == "token" {
		return saver{token: a.ID}
	}
	return saver{agent: UnknownAgent, label: label}
}

func fileKey(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:16])
}

func (t Task) maker() saver {
	return saver{token: t.TokenID, agent: t.Agent, label: t.AgentLabel, connection: t.Connection, outside: t.Outside}
}

func (t Task) input() Input {
	return Input{Name: t.Name, Kind: t.Kind, Enabled: t.Enabled, Cron: t.Cron, Every: t.Every, Event: t.Event, Hook: t.Hook, Ref: t.Ref, Params: t.Params, Prompt: t.Prompt, Model: t.Model, Profile: t.Profile, Display: t.Display}
}

func (t Task) slug() string {
	slug, ok := strings.CutPrefix(t.Source, SourceFile)
	if !ok {
		return ""
	}
	return slug
}

// slugOf is a folder name for a title that no other task has.
func slugOf(title string, taken map[string]string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
		if b.Len() >= 40 {
			break
		}
	}
	base := strings.Trim(b.String(), "-")
	if !workspace.ValidSlug(base) {
		base = "task"
	}
	slug := base
	for n := 2; ; n++ {
		if _, ok := taken[slug]; !ok {
			return slug
		}
		slug = base + "-" + strconv.Itoa(n)
	}
}

func fileText(in *Input, by saver) (string, error) {
	pt := workspace.PromptTask{Title: in.Name, Cron: in.Cron, Every: in.Every, Event: in.Event, Hook: in.Hook, Enabled: in.Enabled, Model: in.Model, Profile: in.Profile, Prompt: in.Prompt}
	text, err := pt.Encode()
	if err != nil {
		return "", ErrInvalid
	}
	// The file is the truth from here on, so the row takes the title and the prompt it can hold.
	if pt, err = workspace.ParseTask(text); err != nil {
		return "", ErrInvalid
	}
	if hookText(pt.Hook) != hookText(in.Hook) {
		return "", ErrInvalid
	}
	in.Name, in.Prompt = pt.Title, pt.Prompt
	if by.agent != "" {
		who := textcap.Line(by.label, 120)
		if who == "" {
			who = "an agent"
		}
		text = strings.Replace(text, "---\n", "---\n# Scheduled by "+who+"; its own note, not the owner's words\n", 1)
	}
	return text, nil
}

func (s *Service) current(old Task, files map[string]string) (slug, was string, err error) {
	if slug = old.slug(); slug == "" {
		return "", "", nil
	}
	was = files[slug]
	if was == "" || fileKey(was) != old.key {
		return "", "", ErrFile
	}
	return slug, was, nil
}

// writeFile puts a prompt task into its file before the row follows. The caller holds filesMu.
func (s *Service) writeFile(old Task, in *Input, by saver) (slug, key string, err error) {
	files, err := s.files.TaskFiles()
	if err != nil {
		return "", "", ErrStorage
	}
	slug, was, err := s.current(old, files)
	if err != nil {
		return "", "", err
	}
	if slug == "" {
		slug = slugOf(in.Name, files)
	}
	text, err := fileText(in, by)
	if err != nil {
		return "", "", err
	}
	if text != was {
		author := ownerAuthor
		if by.agent != "" {
			author = by.label
		}
		if err := s.files.PutTaskFile(slug, was, text, author); err != nil {
			return "", "", ErrFile
		}
	}
	return slug, fileKey(text), nil
}

func (s *Service) dropFile(t Task) error {
	if s.files == nil || t.slug() == "" {
		return nil
	}
	files, err := s.files.TaskFiles()
	if err != nil {
		return ErrStorage
	}
	if files[t.slug()] == "" {
		return nil
	}
	slug, was, err := s.current(t, files)
	if err != nil {
		return err
	}
	if s.files.PutTaskFile(slug, was, "", ownerAuthor) != nil {
		return ErrFile
	}
	return nil
}

// SyncFiles makes the prompt tasks follow their files. by is who changed the files in by.Slugs; the author of any other
// change is not known, and such a task stays off until the owner turns it on.
func (s *Service) SyncFiles(ctx context.Context, by *Author) error {
	if s.files == nil {
		return nil
	}
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	files, err := s.files.TaskFiles()
	if err != nil {
		return ErrStorage
	}
	if err := s.adopt(ctx, files); err != nil {
		return err
	}
	rows, err := s.q.TasksOfSource(ctx, SourceFile)
	if err != nil {
		return ErrStorage
	}
	have := map[string]Task{}
	for _, r := range rows {
		t := fromRow(r)
		have[t.slug()] = t
	}
	var failed error
	for _, slug := range slices.Sorted(maps.Keys(files)) {
		text := files[slug]
		old := have[slug]
		delete(have, slug)
		if old.ID != "" && old.key == fileKey(text) {
			continue
		}
		author := by
		if by != nil && !slices.Contains(by.Slugs, slug) {
			author = nil
		}
		if err := s.follow(ctx, slug, text, old, author); err != nil {
			failed = err
		}
	}
	for _, t := range have {
		if err := s.remove(ctx, t.ID); err != nil && !errors.Is(err, ErrNotFound) {
			failed = err
		}
	}
	return failed
}

// adopt writes files for prompts from before they had any.
func (s *Service) adopt(ctx context.Context, files map[string]string) error {
	rows, err := s.q.ListTasks(ctx)
	if err != nil {
		return ErrStorage
	}
	for _, r := range rows {
		t := fromRow(r)
		if t.Kind != KindAgent || t.Source != "" {
			continue
		}
		in := t.input()
		text, err := fileText(&in, t.maker())
		if err != nil {
			continue
		}
		slug := slugOf(in.Name, files)
		if err := s.files.PutTaskFile(slug, "", text, ownerAuthor); err != nil {
			return ErrStorage
		}
		files[slug] = text
		if err := s.q.SetTaskSource(ctx, db.SetTaskSourceParams{Source: SourceFile + slug, SourceKey: fileKey(text), ID: t.ID}); err != nil {
			return ErrStorage
		}
	}
	return nil
}

func (s *Service) follow(ctx context.Context, slug, text string, old Task, by *Author) error {
	source, key := SourceFile+slug, fileKey(text)
	off := func(status string) error {
		if old.ID == "" {
			return nil
		}
		_ = s.q.DropTaskEvents(ctx, old.ID)
		if _, err := s.q.SetTaskEnabled(ctx, db.SetTaskEnabledParams{UpdatedAt: s.now().Unix(), ID: old.ID}); err != nil {
			return ErrStorage
		}
		_ = s.q.SetTaskLast(ctx, db.SetTaskLastParams{LastAt: s.now().Unix(), LastStatus: status, LastRunID: old.LastRunID, ID: old.ID})
		if err := s.q.SetTaskSource(ctx, db.SetTaskSourceParams{Source: source, SourceKey: key, ID: old.ID}); err != nil {
			return ErrStorage
		}
		return nil
	}
	pt, err := workspace.ParseTask(text)
	if err != nil {
		return off(StatusBadFile)
	}
	in, err := s.Validate(Input{
		Name: pt.Title, Kind: KindAgent, Enabled: pt.Enabled, Cron: pt.Cron, Every: pt.Every, Event: pt.Event, Hook: pt.Hook, Prompt: pt.Prompt,
		Model: pt.Model, Profile: pt.Profile, Display: old.Display,
	})
	if err != nil {
		return off(StatusBadFile)
	}
	same := old.ID != "" && sameRun(old, in)
	var who saver
	switch {
	case by != nil && by.Kind == "owner":
		if same {
			who = old.maker()
		}
	case by != nil && by.Accepted:
		if who = by.saver(); same {
			who = old.maker()
		}
	default:
		who = saver{agent: UnknownAgent}
		if by != nil {
			who = by.saver()
		} else if same = same && sameStart(old, in); same {
			who = old.maker()
		}
		// Nobody but the owner turns a task on by writing a file, and what it runs changes only under who wrote it.
		mine := by != nil && who.token == old.TokenID && who.agent == old.Agent
		in.Enabled = in.Enabled && old.Enabled && (same || mine && in.Hook == nil)
	}
	status := ""
	if s.allowed(ctx, who, in) != nil || who.agent != "" && who.agent != old.Agent && s.full(ctx, who.agent) {
		in.Enabled, status = false, StatusNotAllowed
	}
	if in.Enabled != pt.Enabled {
		if next, err := fileText(&in, who); err == nil && s.files.PutTaskFile(slug, text, next, ownerAuthor) == nil {
			key = fileKey(next)
		}
	}
	t := old
	if old.ID == "" {
		if n, err := s.q.CountTasks(ctx); err != nil || n >= MaxTasks {
			return ErrTooMany
		}
		t, err = s.insert(ctx, who, in, source, key)
	} else {
		t, err = s.replace(ctx, who, old, in, source, key)
	}
	if err == nil && status != "" {
		_ = s.q.SetTaskLast(ctx, db.SetTaskLastParams{LastAt: s.now().Unix(), LastStatus: status, LastRunID: t.LastRunID, ID: t.ID})
	}
	return err
}

func (s *Service) full(ctx context.Context, agent string) bool {
	n, err := s.q.CountAgentTasks(ctx, agent)
	return err != nil || n >= MaxAgentTasks
}
