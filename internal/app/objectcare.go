package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/care"
	"github.com/popcan-app/popcan/internal/objects/desk"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

func (a *App) makeCare(g serverAppGround, d *desk.Desk) *care.Care {
	o := care.Options{
		Gate: a.objects.gate, Desk: d, Clients: d, Runtimes: g.runtimes, Now: time.Now, Log: a.Log,
		Copier: func() serverapps.Copier { return g.copies(a.appCopier()) },
		Moved: func(ctx context.Context) (time.Time, error) {
			at, err := a.Store.Q.StorageMovesChanged(ctx)
			if err != nil || at == 0 {
				return time.Time{}, err
			}
			return time.Unix(at, 0), nil
		},
		Tell: a.tellStorage,
	}
	if own := a.Surfaces.Own; own != nil {
		o.Read, o.OnDisk = own.AppRead, own.OnDisk
		o.Popcan = func(ctx context.Context, after time.Time) error {
			err := own.After(ctx, after)
			if errors.Is(err, backup.ErrBusy) {
				err = errors.Join(serverapps.ErrBusy, err)
			}
			return err
		}
	}
	return care.New(o)
}

// newBucketWarning is what the plan of an app says about a bucket it does not have yet.
func (a *App) newBucketWarning(ctx context.Context, app string, copies spec.Copies, disk string) objects.Warning {
	own := a.Surfaces.Own
	if own == nil {
		return objects.NoBackup
	}
	plan, err := own.PlanFor(ctx, app, wishOf(copies))
	switch {
	case err != nil:
		a.Log.Warn("the backup plan of an app was not read", "err", err)
		return objects.NoBackup
	case plan.Off():
		return objects.NoBackup
	case own.OnDisk(plan.Places, disk):
		return objects.SameDisk
	}
	return ""
}

// bucketKept is the bucket a name in the backups stands for.
func (a *App) bucketKept(ctx context.Context, name string) (db.StorageBucket, bool) {
	all, err := a.Store.Q.StorageBuckets(ctx)
	if err != nil {
		return db.StorageBucket{}, false
	}
	for _, b := range all {
		if spec.BucketOf(b.Name) == name {
			return b, true
		}
	}
	return db.StorageBucket{}, false
}

// keptBuckets are the buckets that go into the backups with one of these apps.
func (a *App) keptBuckets(ctx context.Context, apps map[string]backup.KeptThing) (map[string]backup.KeptThing, error) {
	if !a.objects.built {
		return nil, nil
	}
	all, err := a.objects.desk.Kept(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]backup.KeptThing{}
	for _, b := range all {
		if app, ok := apps[backup.ThingOfApp(b.App)]; ok && b.Own && b.Backup {
			out[backup.ThingOfApp(b.At.Name)] = backup.KeptThing{Name: app.Name + ", files in " + b.Name}
		}
	}
	return out, nil
}

func (a *App) tellStorage(ctx context.Context, n care.Notice) {
	key, err := "storage:"+string(n.Kind)+":"+n.Key, error(nil)
	if n.Over {
		err = a.Store.Q.InboxDoneBySender(ctx, db.InboxDoneBySenderParams{DoneAt: time.Now().Unix(), SenderKey: key})
	} else {
		title, body := storageWords(n)
		_, err = a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: "Storage", SenderKey: key, Title: title, Body: body, Replaces: true, Push: inbox.PushFailure})
	}
	if err != nil {
		a.Log.Warn("the owner was not told about a storage", "err", err)
	}
}

func roughly(bytes int64) string {
	const mb, gb = 1_000_000, 1_000_000_000
	if bytes < gb {
		return strconv.FormatInt(max(bytes, 0)/mb, 10) + " MB"
	}
	return strconv.FormatFloat(float64(bytes)/gb, 'f', 1, 64) + " GB"
}

func storageWords(n care.Notice) (title, body string) {
	name, apps := textcap.Quote(n.Name, 80), ""
	if len(n.Apps) > 0 {
		quoted := make([]string, 0, len(n.Apps))
		for _, x := range n.Apps {
			quoted = append(quoted, textcap.Quote(x, 80))
		}
		apps = " These apps keep files there: " + strings.Join(quoted, ", ") + "."
	}
	switch n.Kind {
	case care.NoticeLow:
		return "The storage " + name + " is nearly full", "Its disk has " + roughly(n.Free) + " left. When it is full, apps cannot save files any more, only read them." + apps + " Delete what you do not need, or move a bucket to another storage in Storage."
	case care.NoticeFull:
		return "The storage " + name + " takes no more files", "Its disk is full, so apps can read their files but not save new ones." + apps + " Make room on that server, or move a bucket to another storage in Storage. Saving works again by itself once there is room."
	case care.NoticeAway:
		return "The storage " + name + " does not answer", "Apps cannot read or save files there." + apps + " Popcan goes on trying. Open Storage to see what is wrong."
	case care.NoticeGone:
		return "The files in " + name + " are gone", "The storage works, but this bucket is not in it any more. Popcan does not start it empty by itself. Bring the app back from a copy, and its files come with it."
	case care.NoticeOld:
		return "Old files of " + name + " still take space", "They were moved to another storage a month ago, and " + roughly(n.Bytes) + " stay where they were. Delete them in Storage when you do not need them."
	}
	return "", ""
}
