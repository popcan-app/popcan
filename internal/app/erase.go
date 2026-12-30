package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/admin"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/backup/export"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/stats"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/vault"
)

// eraseWait is how long the work that is stopped may take to end.
const eraseWait = 20 * time.Second

var errEraseLeft = errors.New("popcan was erased and that was cut off; start the server to finish it, then ask for the link again")

// eraseStays are the names in the data folder "Erase everything" leaves. Every other name goes, also one nobody listed.
var eraseStays = []string{
	// The database is emptied, and the mark goes last.
	"popcan.db", "popcan.db-wal", "popcan.db-shm", admin.ResetMark,
	// The phone, and the backups with their key, stay as the panel says.
	"phone", "phone.update", "backups", "backup-keys", "shelf",
	// The machine keeps its role and what root is asked for. The server apps are erased through them.
	"machine", "host", "apps.erase",
	"lost+found",
}

// eraseBelow says which names stay in a folder that stays only in part.
var eraseBelow = map[string]func(name string) bool{
	// The owner puts files for moving there by hand.
	"backups": func(name string) bool { return name == "areas" || export.Valid(name) },
	"machine": func(name string) bool { return name != "bring" },
}

func erases(name string) bool {
	top, below, _ := strings.Cut(name, "/")
	if keep, partly := eraseBelow[top]; partly {
		first, _, _ := strings.Cut(below, "/")
		return below != "" && !keep(first)
	}
	return !slices.Contains(eraseStays, top)
}

var unescapeMount = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)

// mountedIn finds in the lines of mountinfo what is mounted where a reset erases.
func mountedIn(data, info string) string {
	for l := range strings.Lines(info) {
		f := strings.Fields(l)
		if len(f) < 5 {
			continue
		}
		name, err := filepath.Rel(data, unescapeMount.Replace(f[4]))
		if err == nil && name != "." && filepath.IsLocal(name) && erases(filepath.ToSlash(name)) {
			return name
		}
	}
	return ""
}

// mounted names a folder of the data folder that is mounted from elsewhere. Erasing would empty that disk and then fail.
func mounted(data string) (string, error) {
	info, err := os.ReadFile("/proc/self/mountinfo")
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err == nil {
		data, err = filepath.EvalSymlinks(data)
	}
	if err != nil {
		return "", err
	}
	return mountedIn(data, string(info)), nil
}

// mayErase refuses while something would be lost or cut, and ends the work of the owner.
func (a *App) mayErase(ctx context.Context) error {
	name, err := mounted(a.Config.DataDir)
	if err != nil {
		return err
	}
	if name != "" {
		return api.Coded(http.StatusConflict, "mounted", "another folder or disk is mounted in Popcan's data folder at "+name+"; unmount it first, or what is on it would be erased")
	}
	switch a.restartBusy(ctx) {
	case admin.BusyBackup:
		return api.Coded(http.StatusConflict, "busy", "a backup is being made or restored; wait until it is done")
	case admin.BusyPhone:
		return api.Coded(http.StatusConflict, "busy", "something is being done with the phone; wait until it is done")
	}
	if a.Surfaces.Own != nil {
		if err := a.Surfaces.Own.NoteErased(ctx); err != nil {
			return err
		}
	}
	return a.endWork(ctx)
}

// eraseOpen are what a running server has open or in memory and begins anew itself.
var eraseOpen = []string{stats.File, stats.File + "-wal", stats.File + "-shm", "logs", "speech", "skills", "upkeep.json"}

// eraseReady are folders a running server made at its start and writes into without looking.
var eraseReady = []string{"assets", "link-assets", "storepics", "shelfpics"}

// eraseFiles removes what a reset takes from the data folder and follows no link: one is removed itself.
func eraseFiles(data string, running bool) error {
	root, err := os.OpenRoot(data)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if st, err := root.Lstat("popcan.db"); err != nil || !st.Mode().IsRegular() {
		return errors.Join(errors.New("this is not the data folder of a Popcan"), err)
	}
	if name, err := mounted(data); err != nil {
		return err
	} else if name != "" {
		return fmt.Errorf("another folder or disk is mounted at %s; unmount it first", name)
	}
	if err := backup.EraseNoted(data); err != nil {
		return err
	}
	top, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range top {
		name := e.Name()
		switch keep, partly := eraseBelow[name]; {
		case partly && e.IsDir():
			errs = append(errs, eraseIn(root, name, keep))
		case slices.Contains(eraseStays, name), running && slices.Contains(eraseOpen, name):
		default:
			errs = append(errs, root.RemoveAll(name))
		}
	}
	if running {
		for _, name := range eraseReady {
			errs = append(errs, root.MkdirAll(name, 0o700))
		}
	}
	return errors.Join(errs...)
}

func eraseIn(root *os.Root, dir string, keep func(string) bool) error {
	list, err := fs.ReadDir(root.FS(), dir)
	errs := []error{err}
	for _, e := range list {
		if !keep(e.Name()) {
			errs = append(errs, root.RemoveAll(path.Join(dir, e.Name())))
		}
	}
	return errors.Join(errs...)
}

// cutLinks puts an empty folder in the place of each link among what the parts of a running server empty themselves, so that
// nothing outside the data folder is emptied through it.
func cutLinks(data string) error {
	root, err := os.OpenRoot(data)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	cut := func(name string) error {
		st, err := root.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) || err == nil && st.Mode()&fs.ModeSymlink == 0 {
			return nil
		}
		return errors.Join(err, root.Remove(name), root.Mkdir(name, 0o755))
	}
	var errs []error
	for _, name := range slices.Concat(eraseReady, []string{"logs", "speech"}) {
		errs = append(errs, cut(name))
	}
	below, _ := fs.ReadDir(root.FS(), "speech")
	for _, e := range below {
		errs = append(errs, cut(path.Join("speech", e.Name())))
	}
	return errors.Join(errs...)
}

// FinishErase takes what a reset that was cut off left in the data folder, before anything of it is opened. What is not a
// file goes later, in admin.Service.FinishReset.
func FinishErase(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	if _, err := os.Stat(cfg.Path(admin.ResetMark)); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	st, err := store.Open(ctx, cfg.DatabasePath())
	if err != nil {
		return err
	}
	left, err := admin.ResetUnfinished(ctx, st.Q, cfg.DataDir)
	if err = errors.Join(err, st.Close()); err != nil || !left {
		return err
	}
	// A server that runs may be at it, and has open what would go here.
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Listen)
	if err != nil {
		return err
	}
	defer func() { _ = ln.Close() }()
	if err := eraseFiles(cfg.DataDir, false); err != nil {
		return fmt.Errorf("popcan was erased and some files of before cannot be removed: %w", err)
	}
	log.Info("the files a reset left when it was cut off are gone")
	return nil
}

// endWork stops chats, runs and calls, which would write into what is erased.
func (a *App) endWork(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, eraseWait)
	defer cancel()
	var errs []error
	ag := a.Agents
	if ag.Agent != nil {
		errs = append(errs, ag.Agent.EndAll(ctx))
	}
	if ag.Runs != nil {
		errs = append(errs, ag.Runs.EndAll(ctx))
	}
	if ag.VisitorRuns != nil {
		errs = append(errs, ag.VisitorRuns.EndAll(ctx))
	}
	if a.Surfaces.Calls != nil {
		errs = append(errs, a.Surfaces.Calls.EndAll(ctx))
	}
	if err := errors.Join(errs...); err != nil {
		a.Log.Warn("the work before a reset did not end", "err", err)
		return api.Coded(http.StatusConflict, "busy", "a chat, a skill or a call did not stop; try again in a minute")
	}
	return nil
}

// eraseRest does what follows once the database is empty. Every part is tried, also after one that failed.
func (a *App) eraseRest(ctx context.Context, keyring *vault.Keyring) error {
	ctx = context.WithoutCancel(ctx)
	a.Settings.Forget()
	a.earlier.forget()
	var errs []error
	try := func(what string, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", what, err))
		}
	}
	if e := a.serverSide.engine; e != nil {
		try("server apps", e.reset())
	}
	// The database is empty already; this tells what still works for the apps, such as their port.
	try("the setting of server apps", a.Settings.Reset(ctx, serverapps.Setting))
	try("work", a.endWork(ctx))
	if a.tunnel != nil {
		a.tunnel.Forget()
	}
	try("links", cutLinks(a.Config.DataDir))
	if a.localSpeech != nil {
		try("speech", a.localSpeech.Forget(ctx))
	}
	ag := a.Agents
	if ag.External != nil {
		if err := ag.External.Reset(ctx); err != nil {
			a.Log.Warn("external agents were not removed", "error", err)
		}
	}
	if ag.Skills != nil {
		try("workspace", ag.Skills.BeginAnew(ctx))
	}
	if ag.Data != nil {
		try("databases of skills", ag.Data.Clear())
	}
	if ag.Storage != nil {
		try("files of skills", ag.Storage.Clear())
	}
	if a.Surfaces.Calls != nil {
		a.Surfaces.Calls.Forget(ctx)
	}
	if a.Upkeep != nil {
		a.Upkeep.Forget()
	}
	if a.System != nil {
		try("updates of the machines", a.System.Forget())
	}
	if a.Saved != nil {
		// The phone keeps its files. Those of now are looked at before the next owner's, whose first one would be no news else.
		try("saved files", a.Saved.Anew(ctx))
		a.wakeFiles()
	}
	try("other servers", a.machines.service.Forget(ctx))
	try("popcan.app", a.Surfaces.Link.Forget(ctx))
	try("statistics", a.Stats.Forget(ctx))
	try("apps that were put away", backup.EraseNoted(a.Config.DataDir))
	try("backups", errors.Join(a.Surfaces.Backups.Forget(), a.Surfaces.Own.Forget()))
	try("stash", keyring.Forget())
	try("files", eraseFiles(a.Config.DataDir, true))
	try("log", a.serverLog.Forget())
	if a.serverLog == nil {
		try("log", os.RemoveAll(a.Config.Path("logs")))
	}
	if err := errors.Join(errs...); err != nil {
		a.Log.Error("not everything is erased; the next start goes on", "err", err)
		return err
	}
	select {
	case a.skillsAnew <- struct{}{}:
	default:
	}
	a.Log.Info("popcan was reset; open the new setup link")
	return a.PrintLink(ctx, os.Stdout, auth.PurposeSetup)
}
