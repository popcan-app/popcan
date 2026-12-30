package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/workspace"
)

const landedWithin = 30 * time.Second

// serverFiles keeps the files of server apps in the workspace, server/<app>/.
type serverFiles struct{ sk *skills.Service }

func filesOf(texts map[string]string) (serverapps.ServerAppFiles, error) {
	answers, err := workspace.ParseAnswers(texts[workspace.AnswersFile])
	if err != nil {
		return serverapps.ServerAppFiles{}, serverapps.ErrInvalid
	}
	return serverapps.ServerAppFiles{Compose: texts[workspace.ComposeFile], Override: texts[workspace.OverrideFile], Answers: answers}, nil
}

func (s serverFiles) Put(ctx context.Context, app string, f serverapps.ServerAppFiles, by serverapps.By) (string, error) {
	answers, err := workspace.EncodeAnswers(f.Answers)
	if err != nil {
		return "", err
	}
	if now, err := s.sk.ServerFiles(app, ""); err == nil {
		if same, err := workspace.ParseAnswers(now[workspace.AnswersFile]); err == nil && maps.Equal(same, f.Answers) {
			answers = now[workspace.AnswersFile]
		}
	}
	author := by.Label
	if by.Owner {
		author = "Owner"
	}
	var own map[string]skills.ServerOwnPut
	if f.Own != nil {
		own = make(map[string]skills.ServerOwnPut, len(f.Own))
		for name, x := range f.Own {
			own[name] = skills.ServerOwnPut{Blob: x.Blob, Data: string(x.Data), Run: x.Run}
		}
	}
	tree, err := s.sk.PutServerFiles(ctx, app, map[string]string{
		workspace.ComposeFile: f.Compose, workspace.OverrideFile: f.Override, workspace.AnswersFile: answers,
	}, own, author)
	if errors.Is(err, skills.ErrServerFull) {
		return "", fmt.Errorf("%w: %w", serverapps.ErrFilesFull, err)
	}
	if errors.Is(err, workspace.ErrPath) {
		return "", fmt.Errorf("%w: %w", serverapps.ErrName, err)
	}
	if errors.Is(err, skills.ErrInvalid) {
		err = fmt.Errorf("%w: %w", serverapps.ErrInvalid, err)
	}
	return tree, err
}

func (s serverFiles) Get(_ context.Context, app, tree string) (serverapps.ServerAppFiles, error) {
	texts, err := s.sk.ServerFiles(app, tree)
	if errors.Is(err, skills.ErrNotFound) {
		return serverapps.ServerAppFiles{}, serverapps.ErrNotFound
	}
	if err != nil {
		return serverapps.ServerAppFiles{}, err
	}
	f, err := filesOf(texts)
	if err != nil {
		return f, err
	}
	own, err := s.sk.ServerOwn(app, tree)
	f.Own = toolbox.OwnFiles(own)
	return f, err
}

func (s serverFiles) Data(_ context.Context, app, tree, name string) ([]byte, error) {
	own, err := s.sk.ServerOwn(app, tree)
	if err != nil && !errors.Is(err, skills.ErrNotFound) {
		return nil, err
	}
	i := slices.IndexFunc(own, func(f skills.ServerOwn) bool { return f.Name == name })
	if i < 0 {
		return nil, serverapps.ErrNotFound
	}
	data, err := s.sk.ServerOwnData(own[i])
	return []byte(data), err
}

func (s serverFiles) Remove(ctx context.Context, app string) error {
	return s.sk.DeleteServerFiles(ctx, app, "Owner")
}

func (s serverFiles) Newest(context.Context) (map[string]string, error) { return s.sk.ServerTrees() }

func (s serverFiles) History(_ context.Context, app, before string, most int) ([]serverapps.FileVersion, string, error) {
	all, more, err := s.sk.ServerHistory(app, before, most)
	out := make([]serverapps.FileVersion, 0, len(all))
	for _, v := range all {
		out = append(out, serverapps.FileVersion{ServerAppVersionOf: serverapps.ServerAppVersionOf{Version: v.Hash, At: v.At, By: v.Author, Says: v.Message, Files: v.Files}, Tree: v.Tree})
	}
	return out, more, notThere(err)
}

func (s serverFiles) Differences(_ context.Context, app, from, to string) ([]serverapps.ServerAppFileDiff, error) {
	all, err := s.sk.ServerDifferences(app, from, to)
	out := make([]serverapps.ServerAppFileDiff, 0, len(all))
	for _, d := range all {
		out = append(out, serverapps.ServerAppFileDiff{
			Path: d.Path, Status: d.Status, Patch: d.Patch, Cut: d.Cut, Text: d.Text, Old: d.Old, New: d.New, OldRun: d.OldRun, NewRun: d.NewRun,
		})
	}
	return out, notThere(err)
}

func (s serverFiles) Guide(_ context.Context, app string) (string, error) {
	text, err := s.sk.ServerGuide(app)
	return text, notThere(err)
}

func notThere(err error) error {
	if errors.Is(err, skills.ErrNotFound) {
		return serverapps.ErrNotFound
	}
	return err
}

// serverWorkspace tells server apps what the owner changed in server/ of the workspace.
type serverWorkspace struct {
	a     *App
	files serverapps.Files
	apps  serverapps.Service
}

func (w serverWorkspace) On(ctx context.Context) bool { return w.a.serverAppsOn(ctx) }

func (w serverWorkspace) Landed(ctx context.Context, app string) {
	ctx, cancel := context.WithTimeout(ctx, landedWithin)
	defer cancel()
	f, err := w.files.Get(ctx, app, "")
	if err == nil && f.Compose != "" {
		_, err = w.apps.PutDraft(ctx, app, f, serverapps.By{Key: "owner", Owner: true})
	}
	if err != nil && !errors.Is(err, serverapps.ErrNotFound) {
		w.a.Log.Warn("a changed file of a server app made no plan", "app", app, "err", err)
	}
}
