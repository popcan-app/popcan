package app

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/netip"
	"os"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/clouds/dropbox"
	"github.com/popcan-app/popcan/internal/backup/clouds/google"
	"github.com/popcan-app/popcan/internal/backup/clouds/onedrive"
	"github.com/popcan-app/popcan/internal/backup/doors"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/backup/rest"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/machines/handover"
	"github.com/popcan-app/popcan/internal/machines/shelf"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/notify"
	"github.com/popcan-app/popcan/internal/stats"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/tunnel/fence"
	"github.com/popcan-app/popcan/internal/upkeep"
	"github.com/popcan-app/popcan/internal/vault"
	"github.com/popcan-app/popcan/internal/webhooks"
)

const (
	backupKeySender  = "system:backups:key"
	backupDiskSender = "system:backups:disk:"

	jobBackups = "backups"
	backupRoom = 10 * time.Minute
)

// WithBackupEngine keeps backups with e instead of restic in a container.
func WithBackupEngine(e engine.Engine) Option { return func(a *App) { a.backupEngine = e } }

type noRunner struct{}

func (noRunner) Run(context.Context, engine.Command) (int, error) { return 0, engine.ErrCannotRun }

// ownNetworks refuses the networks of Popcan's own containers, where the server is in one of them.
func ownNetworks(addrs ifaceAddrs, contained bool) func(netip.Addr) bool {
	return func(ip netip.Addr) bool {
		ip = ip.Unmap()
		if !dialguard.Network.Allows(ip) {
			return false
		}
		if !contained {
			return true
		}
		list, err := addrs()
		return err == nil && !dialguard.Within(ipNets(list), ip)
	}
}

func providers() map[clouds.Cloud]clouds.Provider {
	c := doors.PublicClient()
	return map[clouds.Cloud]clouds.Provider{clouds.Google: google.New(c), clouds.Dropbox: dropbox.New(c), clouds.OneDrive: onedrive.New(c)}
}

// openPlaces answers the places and the door to those the backup program does not reach by itself.
func (a *App) openPlaces(contained bool) (*places.Book, *rest.Door, error) {
	door, allow := rest.New(time.Now), ownNetworks(net.InterfaceAddrs, contained)
	var book *places.Book
	ways := doors.New(doors.Options{
		Door: door, Providers: providers(), Clients: clouds.Clients(), Cloud: doors.PublicClient(), Allow: allow, Now: time.Now,
		Machine: shelf.Through(func(ctx context.Context, machine string) (net.Conn, error) {
			if a.machines.service == nil {
				return nil, wire.ErrAway
			}
			return a.machines.service.DialShelf(ctx, machine)
		}).Open,
		Renew: func(id string, was, now engine.Secret) error { return book.Renew(id, was, now) },
	})
	book, err := places.Open(places.Options{
		Keys: backup.KeysDir(a.Config.DataDir), Areas: backup.AreasDir(a.Config.DataDir), Disks: backupDisks{a}, Free: freeAt, Allow: allow, Doors: ways,
		Apps: func(address, bucket string) bool { return a.objects.hasBucket(address, bucket) },
	})
	return book, door, err
}

// backupsWay leads the runs of the backup program: to the door inside this process, or to the network.
func backupsWay(door *rest.Door) func(context.Context, string) (net.Conn, error) {
	out := &net.Dialer{Timeout: 10 * time.Second, Control: dialguard.Network.Control(fence.ErrRefused)}
	inside := net.JoinHostPort(rest.Host, strconv.Itoa(rest.Port))
	return func(ctx context.Context, address string) (net.Conn, error) {
		if address == inside {
			return door.Dial(ctx)
		}
		return out.DialContext(ctx, "tcp", address)
	}
}

func (a *App) wireBackups(ctx context.Context, now func() time.Time) error {
	svc := backup.New(a.Store.DB, a.Store.Q, a.Config.DataDir, now)
	a.Surfaces.Backups = svc
	a.closers = append(a.closers, svc.Close)
	svc.SetFree(a.diskFree)
	if err := svc.Recover(ctx); err != nil {
		return err
	}
	failed := func(ctx context.Context, id, code string) {
		a.emit(ctx, webhooks.EventBackupFailed, map[string]string{"backup": id, "code": code})
	}
	finished := func(ctx context.Context, id string) {
		a.emit(ctx, webhooks.EventBackupFinished, map[string]string{"backup": id})
	}
	contained := inContainer(os.Stat)
	book, door, err := a.openPlaces(contained)
	a.closers = append(a.closers, func() error { door.Close(); return nil })
	if err != nil {
		a.Log.Error("the places of the backups cannot be read; only this server is used", "err", err)
	}
	a.machines.notes = notesIn(book)
	a.watch.places = book
	eng, sweep := a.backupEngine, func(context.Context) error { return nil }
	switch {
	case eng != nil:
	case a.Settings.Get(ctx, "devices.provider") == "fake":
		eng = restic.New(noRunner{})
	default:
		owner, err := a.engineOwner(ctx)
		if err != nil {
			return err
		}
		reach := a.engineConfig()
		runner := docker.NewBackups(owner, func(ctx context.Context) docker.Config {
			c := reach(ctx)
			c.SidecarImage = a.Settings.Get(ctx, "devices.sidecarImage")
			return c
		}).Through(backupsWay(door), 0)
		eng, sweep = restic.New(runner), runner.Sweep
	}
	if eng, err = a.phoneElsewhere(eng); err != nil {
		return err
	}
	a.serverSide.comes = make(chan struct{}, 1)
	own := svc.Own(backup.Options{
		Engine: eng, Sweep: sweep, Places: book, Version: Version, Log: a.Log, Opens: opensStash, Tell: a.tellBackup, KeyBack: a.backupKeyBack, Late: a.tellLate, Failed: failed, Finished: finished, Coming: a.appsCome, About: a.aboutServer, Phone: a.machinesOn, Comes: a.diskComes, Unplug: a.unplugDisk, OpenDisk: a.openDisk, Clouds: providers(), Clients: clouds.Clients(), Settled: a.phoneIsUp, Came: handover.CameFile(machineDir(a.Config)),
		Packed: func() { a.Stats.Mark(stats.BackupMovedOut) }, Dropped: func() { a.Stats.Mark(stats.RestoreDropped) },
	})
	a.Surfaces.Own = own
	own.SetWeekly(a.weeklyTry)
	own.SetKept(a.keptThings)
	own.OnPhoneFailure(func(ctx context.Context, id string, why backup.BackupTrouble) {
		body := "Backup " + id + " of the phone failed (" + string(why) + "). Open the copies of the phone to try again."
		if why == backup.TroubleNoSpace {
			body = "There was not enough free space for a backup of the phone. Free some in Settings, then try again."
		}
		_ = a.Notify.Failed(ctx, notify.Failure{Sender: "Backups", Title: "A backup of the phone failed", Body: body})
		failed(ctx, id, string(why))
	})
	window := func(ctx context.Context) time.Duration {
		return time.Duration(a.Settings.Int(ctx, "stash.revealMinutes")) * time.Minute
	}
	backup.Register(a.API, own, a.Auth, window)
	backup.RegisterOwn(a.API, own, a.Auth, window, now)
	backup.RegisterSignIns(a.API, own, a.Auth, window, now)
	backup.RegisterParts(a.API, own, a.Auth, window, now)
	backup.RegisterArrival(a.API, own, backup.ArrivalOptions{
		Check: func(ctx context.Context, token string) error {
			return a.Auth.CheckSetupToken(ctx, auth.PurposeSetup, token)
		},
		CanRestart: a.restartable, Restart: a.restart, Opened: a.movedTo, Disks: a.popcanDisks,
	})
	a.stopArrival = func(ctx context.Context) error { return own.StopArrival(ctx, false) }
	return nil
}

// phoneIsUp says that the phone is up or is not to be.
func (a *App) phoneIsUp(ctx context.Context) bool {
	return a.Fleet == nil || a.Fleet.Ready() || a.Fleet.Off(ctx)
}

func (a *App) aboutServer(ctx context.Context) (owner, address string) {
	if st, err := a.Auth.State(ctx); err == nil {
		owner = st.Name
	}
	return owner, a.origin(ctx)
}

func opensStash(ctx context.Context, conn *sql.DB, keyFile string) error {
	return vault.Opens(ctx, conn, keyFile)
}

func (a *App) tellBackup(ctx context.Context, n backup.Notice) {
	title, body := backupWords(n)
	if n.Why == backup.TroubleKey && n.Place == "" {
		if _, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: "Backups", SenderKey: backupKeySender, Title: title, Body: body, Replaces: true}); err != nil {
			a.Log.Warn("the owner was not told that the backup key is missing", "err", err)
		}
		return
	}
	if n.Unplug || n.Unseen {
		if _, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: "Backups", SenderKey: backupDiskSender + n.Place, Title: title, Body: body, Replaces: true}); err != nil {
			a.Log.Warn("the owner was not told about a disk for backups", "place", n.Place, "err", err)
		}
		return
	}
	_ = a.Notify.Failed(ctx, notify.Failure{Sender: "Backups", Title: title, Body: body})
}

func (a *App) backupKeyBack(ctx context.Context) {
	if err := a.Store.Q.InboxDoneBySender(ctx, db.InboxDoneBySenderParams{DoneAt: time.Now().Unix(), SenderKey: backupKeySender}); err != nil {
		a.Log.Warn("the notice about the backup key stays", "err", err)
	}
}

func backupWords(n backup.Notice) (title, body string) {
	where := "on this server"
	if n.Name != "" {
		where = "in " + n.Name
	}
	switch {
	case n.Unplug:
		return "You can unplug " + n.Name + " now", "All backups for this disk are on it. Plug it in again when you want newer ones there."
	case n.Unseen:
		return "No new backups on " + n.Name + " for two weeks", "This disk has not been connected for at least 14 days. Plug it in, and the backups start by themselves. Popcan tells you when you can unplug it."
	case n.Phone && n.Half && n.Why == backup.TroubleNoSpace:
		return "The phone stays off", "The server ran out of space while a backup of the phone was put back, so the phone's data is not whole. Free some in Settings, then restore a backup again on the phone's page."
	case n.Phone && n.Half:
		return "The phone stays off", "A backup of the phone was not put back whole, so the phone does not start. Restore a backup again on the phone's page."
	case n.Phone && n.Why == backup.TroubleNoSpace:
		return "Your phone is not here yet", "There is not enough free space to bring the phone from your old server back. Free some in Settings. Popcan tries again by itself, and the phone stays off until then. To begin with an empty phone instead, open the copies of the phone."
	case n.Phone:
		return "Your phone is not here yet", "The phone from your old server could not be brought back (" + string(n.Why) + "). Popcan tries again by itself, and the phone stays off until then. To begin with an empty phone instead, open the copies of the phone."
	case n.Mended:
		return "A backup key was put back", "Somebody or something removed or damaged a key of the backups " + where + ". Popcan put it back. If it was not you, open Backups and start over."
	case n.Whole:
		return "Damaged backups are repaired", "The damaged data in the backups " + where + " was repaired. All of them are whole again."
	case n.Kept:
		return "Earlier backups stay", "The earlier backups " + where + " cannot be deleted by Popcan. They stay there, and Popcan does not use them any more. Delete them yourself if you do not want them."
	case n.Why == backup.TroubleKey && n.Place == "":
		return "The backup key is missing", "Popcan cannot read its backup key, so no backup is made. Open Backups and put the saved key back, or start over."
	case n.Backup != "" && n.Why == backup.TroubleNoSpace:
		return "A backup failed", "There was not enough free space for a backup. Free some in Settings, then back up again."
	case n.Backup != "":
		return "Backups fail", "The last planned backups of Popcan failed (" + string(n.Why) + "). Open Backups to see why."
	}
	switch n.Why {
	case backup.TroubleDamaged:
		return "A backup is damaged", "A check found damaged data in the backups " + where + ". Popcan repairs what it can. Open Backups to see whether all of them are whole again."
	case backup.TroubleNoSpace:
		return "No room for backups", "There is no room left for the backups " + where + "."
	case backup.TroubleHostKey:
		return "A backup server has another key", "The server for the backups " + where + " shows another host key than the one you accepted. Nothing is sent there until you compare it and change the place."
	case backup.TroubleSignedOut:
		return "Sign in again for backups", "The backups " + where + " take the sign-in no more. Open Backups and sign in again. Backups go on in the other places."
	case backup.TroubleGone:
		return "Backups are gone", "The backups " + where + " are not there any more. Open Backups and test the place to begin new ones."
	case backup.TroubleTaken:
		return "Another server uses these backups", "Another Popcan writes to the backups " + where + " now, so this one stopped."
	}
	return "A place for backups has a problem", "The backups " + where + " cannot be reached or written (" + string(n.Why) + "). Popcan goes on trying. Open Backups to see more."
}

func (a *App) backupFacts(ctx context.Context) home.BackupFacts {
	st, err := a.Surfaces.Own.Status(ctx)
	if err != nil {
		return home.BackupFacts{}
	}
	f := home.BackupFacts{Count: st.Count}
	if st.Last != nil {
		f.LastFinished, f.LastOK = max(st.Last.Finished, st.Last.Created), st.Last.Status == "done" || st.Last.Status == "deleting"
	}
	return f
}

// upkeepBackups frees room in each place, reads a part back and tries a restore, as the plan says.
func (a *App) upkeepBackups(ctx context.Context) (upkeep.Outcome, error) {
	n, err := a.Surfaces.Own.Upkeep(ctx)
	switch {
	case errors.Is(err, backup.ErrBusy):
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeBusy, Count: int64(n)}, nil
	case errors.Is(err, engine.ErrCannotRun), errors.Is(err, backup.ErrKeyFile):
		return upkeep.Outcome{Status: upkeep.Skipped, Code: codeNoSupport}, nil
	case err == nil && n == 0:
		return upkeep.Outcome{Status: upkeep.Nothing}, nil
	}
	return upkeep.Outcome{Count: int64(n)}, err
}
