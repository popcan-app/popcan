package app

import (
	"context"
	"io"
	"math"
	"net/http"
	"os"

	"github.com/popcan-app/popcan/internal/disks"
	"github.com/popcan-app/popcan/internal/home/host"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/run/podman"
)

// maxDiskFile is more than any file about the disks may have.
const maxDiskFile = 1 << 20

func readDiskFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, maxDiskFile))
}

// disksForApps are the further disks of this machine for what runs server apps here. read is readDiskFile unless a test has its own.
func disksForApps(read func(path string) ([]byte, error)) func() []podman.Disk {
	if read == nil {
		read = readDiskFile
	}
	eyes := disks.Eyes{Here: func() *wire.Disks { return disks.Read(read).Fit() }, ReadFile: read}
	return func() []podman.Disk {
		out := []podman.Disk{}
		for _, d := range eyes.See() {
			out = append(out, podman.Disk(d))
		}
		return out
	}
}

// makeDisks comes before everything that keeps something on a disk.
func (a *App) makeDisks() {
	read := a.diskFiles
	if read == nil {
		read = readDiskFile
	}
	a.Disks = disks.New(disks.Options{
		Store: a.Store, Log: a.Log,
		Here:     func() *wire.Disks { return disks.Read(read).Fit() },
		Machines: a.diskMachines,
		Room: func() (free, size int64) {
			all, left, err := host.OS{}.Statfs(a.Config.DataDir)
			if err != nil {
				return 0, 0
			}
			return int64(min(left, math.MaxInt64)), int64(min(all, math.MaxInt64))
		},
		Left: func(folder string) int64 {
			if free, err := freeAt(folder); err == nil {
				return free
			}
			return -1
		},
		TellHere: func(w wire.DiskWish) error { return helper.WishDisks(wishesDir(a.Config), w) },
		Tell: func(ctx context.Context, id string, w wire.DiskWish) error {
			return a.machines.service.TellDisks(ctx, id, w)
		},
		Holders: []disks.Holder{disks.HolderFunc(a.onDisks)},
		Notice: func(ctx context.Context, title, body string, push bool) error {
			m := inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: "Disks", SenderKey: "system:disks", Title: title, Body: body}
			if push {
				m.Push = inbox.PushFailure
			}
			_, err := a.Surfaces.Inbox.Post(ctx, m)
			return err
		},
		Quiet: func(ctx context.Context) bool { return a.Upkeep != nil && a.Upkeep.Open(ctx) },
		Audit: func(ctx context.Context, actor, action, target string) {
			if a.Audit != nil {
				_ = a.Audit.Record(ctx, actor, action, target, http.StatusOK)
			}
		},
		ReadFile: read,
	})
}

// wireDisks comes once the machines are known.
func (a *App) wireDisks(ctx context.Context) {
	a.disksKnow.Store(true)
	disks.Register(a.API, a.Disks, a.recentOwner)
	if scheduledUpkeep {
		a.background(ctx, a.Disks.Run)
	}
}

func (a *App) diskMachines(ctx context.Context) ([]disks.Machine, error) {
	if !a.disksKnow.Load() {
		return nil, disks.ErrNotReady
	}
	list, err := a.machines.service.Systems(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]disks.Machine, 0, len(list))
	for _, m := range list {
		away := m.State == machines.Away || m.State == machines.Leaving
		out = append(out, disks.Machine{ID: m.ID, Name: m.Name, Main: m.Main, Away: away && !m.Main, Size: m.Disk, Free: m.DiskFree, Disks: m.Disks})
	}
	return out, nil
}
