package skills

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/workspace"
)

// ServerApps is what the workspace has to know of the apps on the server, whose files are server/<app>/.
type ServerApps interface {
	On(ctx context.Context) bool
	// Landed hears that the owner changed the files of an app on main. It runs with no lock held.
	Landed(ctx context.Context, app string)
}

const keepServerFile = "is kept with server_app_draft, which makes the plan from it; workspace_apply does not land it"

// SetServerApps is called once, before anything lands. Without it the workspace has no server/.
func (s *Service) SetServerApps(a ServerApps) {
	s.serverApps.Store(&a)
}

func (s *Service) serverSide(ctx context.Context) ServerApps {
	a := s.serverApps.Load()
	if a == nil || !(*a).On(ctx) {
		return nil
	}
	return *a
}

func inServer(p string) bool { return strings.HasPrefix(p, workspace.Server+"/") }

// planFile is the first path a plan of a server app is made from.
func planFile(paths []string) string {
	i := slices.IndexFunc(paths, func(p string) bool { _, plan, _ := workspace.ServerFile(p); return plan })
	if i < 0 {
		return ""
	}
	return paths[i]
}

// checkServerFile says what is wrong with a changed file of server/, and "" when nothing is.
func (s *Service) checkServerFile(ctx context.Context, p, text string) string {
	if s.serverSide(ctx) == nil {
		return "is outside the workspace's folders"
	}
	if strings.HasSuffix(p, "/"+workspace.AnswersFile) {
		if _, err := workspace.ParseAnswers(text); err != nil {
			return strings.TrimPrefix(err.Error(), "workspace: ")
		}
	}
	return ""
}

func (s *Service) serverLanded(ctx context.Context, paths []string) {
	a := s.serverSide(ctx)
	if a == nil {
		return
	}
	apps := map[string]bool{}
	for _, p := range paths {
		if app, plan, _ := workspace.ServerFile(p); plan {
			apps[app] = true
		}
	}
	for _, app := range slices.Sorted(maps.Keys(apps)) {
		a.Landed(context.WithoutCancel(ctx), app)
	}
}

// ServerFiles are the files the plan of an app is made from, by name, on main or in a tree PutServerFiles answered.
func (s *Service) ServerFiles(app, tree string) (map[string]string, error) {
	return s.repo.serverFiles(app, tree)
}

// DraftServerFiles is ServerFiles as the caller's draft has them. A ConflictError names those main changed too.
func (s *Service) DraftServerFiles(c Caller, app string) (map[string]string, error) {
	if !compose.ValidName(app) {
		return nil, ErrInvalid
	}
	s.leases.Touch(ActorOf(c))
	v, err := s.repo.View(ActorOf(c))
	if err != nil {
		return nil, err
	}
	dir := workspace.Server + "/" + app + "/"
	out, conflicts := map[string]string{}, []string{}
	for _, name := range workspace.PlanFiles() {
		if slices.Contains(v.Conflicts, dir+name) {
			conflicts = append(conflicts, dir+name)
		}
		if b, ok := v.Files[dir+name]; ok {
			if out[name], err = s.repo.Blob(b); err != nil {
				return nil, err
			}
		}
	}
	if len(conflicts) > 0 {
		return nil, &ConflictError{Paths: conflicts}
	}
	return out, nil
}

// PutServerFiles makes these the files of an app on main and answers the tree that names this version of them. A file
// without text goes; the notes beside them stay. Characters nobody sees are left out in the block of a catalogue and
// refused elsewhere, as in every file agents write.
func (s *Service) PutServerFiles(ctx context.Context, app string, files map[string]string, author string) (string, error) {
	files = maps.Clone(files)
	for _, name := range []string{workspace.ComposeFile, workspace.OverrideFile} {
		if text := files[name]; text != "" {
			files[name] = string(compose.Visible([]byte(text)))
		}
	}
	if err := hiddenIn(files); err != nil {
		return "", err
	}
	tree, changed, err := s.repo.putServerFiles(app, files, author)
	if len(changed) > 0 {
		s.outdate(ctx, changed, nil)
	}
	return tree, err
}

// DeleteServerFiles removes the folder of an app from main, notes too. Older versions stay in the history.
func (s *Service) DeleteServerFiles(ctx context.Context, app, author string) error {
	if !compose.ValidName(app) {
		return ErrInvalid
	}
	dir := workspace.Server + "/" + app + "/"
	s.repo.mu.Lock()
	defer s.repo.mu.Unlock()
	_, err := s.repo.change("server", "Delete the server app "+app, author, func(t workspace.Tree) error {
		maps.DeleteFunc(t, func(p string, _ workspace.Blob) bool { return strings.HasPrefix(p, dir) })
		return nil
	})
	return err
}

// ServerTrees answers the newest tree of every server app that has a compose file.
func (s *Service) ServerTrees() (map[string]string, error) {
	r := s.repo
	r.mu.Lock()
	defer r.mu.Unlock()
	main, err := r.main()
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for p := range main {
		app, _, _ := workspace.ServerFile(p)
		if app == "" || p != workspace.Server+"/"+app+"/"+workspace.ComposeFile {
			continue
		}
		h, err := r.writeTree(planTree(main, app))
		if err != nil {
			return nil, err
		}
		out[app] = h.String()
	}
	return out, nil
}

// planTree has the plan files of an app alone.
func planTree(t workspace.Tree, app string) workspace.Tree {
	out := workspace.Tree{}
	for _, name := range workspace.PlanFiles() {
		if b, ok := t[workspace.Server+"/"+app+"/"+name]; ok {
			out[name] = b
		}
	}
	return out
}

func (r *Repo) serverFiles(app, tree string) (map[string]string, error) {
	if !compose.ValidName(app) || tree != "" && !validTreeHash(tree) {
		return nil, ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var files workspace.Tree
	if tree == "" {
		main, err := r.main()
		if err != nil {
			return nil, err
		}
		files = planTree(main, app)
	} else if r.r.Storer.HasEncodedObject(plumbing.NewHash(tree)) == nil {
		var err error
		if files, err = r.tree(plumbing.NewHash(tree)); err != nil {
			return nil, err
		}
	}
	if len(files) == 0 {
		return nil, ErrNotFound
	}
	out := map[string]string{}
	for name, b := range files {
		var err error
		if out[name], err = r.blob(b); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Repo) putServerFiles(app string, files map[string]string, author string) (tree string, changed []string, err error) {
	if !compose.ValidName(app) || files[workspace.ComposeFile] == "" {
		return "", nil, ErrInvalid
	}
	for name, text := range files {
		if !slices.Contains(workspace.PlanFiles(), name) || len(text) > MaxFileBytes {
			return "", nil, ErrInvalid
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var next workspace.Tree
	_, err = r.change("server", "Update the server app "+app, author, func(t workspace.Tree) error {
		was := maps.Clone(t)
		for _, name := range workspace.PlanFiles() {
			p := workspace.Server + "/" + app + "/" + name
			if files[name] == "" {
				delete(t, p)
				continue
			}
			b, err := r.putBlob(files[name])
			if err != nil {
				return err
			}
			t[p] = b
		}
		next, changed = t, workspace.Changed(was, t)
		return nil
	})
	if err != nil {
		return "", nil, fmt.Errorf("the files of a server app: %w", err)
	}
	h, err := r.writeTree(planTree(next, app))
	return h.String(), changed, err
}
