package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/calls"

	"github.com/popcan-app/popcan/internal/admin"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/bookings"
	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/codes"
	"github.com/popcan-app/popcan/internal/contacts"
	"github.com/popcan-app/popcan/internal/doctor"
	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/home/host"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/link"
	"github.com/popcan-app/popcan/internal/link/assets"
	"github.com/popcan-app/popcan/internal/link/portal"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/tickets"
	"github.com/popcan-app/popcan/internal/vault"
	"github.com/popcan-app/popcan/internal/wallet"
	"github.com/popcan-app/popcan/internal/webhooks"
)

type Surfaces struct {
	Inbox      *inbox.Service
	Stash      *vault.Service
	Asks       *asks.Service
	SendLimits *sendlimits.Service
	SignIn     *signin.Service
	Secrets    *signin.Mask
	Wallet     *wallet.Service
	// Backups are the copies of the phone, Own is Popcan's own backup beside them.
	Backups  *backup.Service
	Own      *backup.Popcan
	Admin    *admin.Service
	Contacts *contacts.Service
	Calendar *calendar.Service
	Bookings *bookings.Service
	Link     *link.Service
	Tickets  *tickets.Service
	Home     *home.Service
	Mail     *mail.Service
	Numbers  *numbers.Service
	Calls    *calls.Service
	Codes    *codes.Service
	Webhooks *webhooks.Service
}

func count(name, scope string, n func(ctx context.Context) int) shell.Source {
	return shell.SourceFunc(func(ctx context.Context, s *shell.Status) {
		if shell.Sees(ctx, scope) {
			s.Counts[name] = n(ctx)
		}
	})
}

func (a *App) wireSurfaces(ctx context.Context) error {
	now := time.Now
	a.Surfaces.Inbox = inbox.New(a.Store.Q, now, a.Log)
	a.Surfaces.Inbox.Limit(a.agentPolicy, a.keptApps)
	inbox.Register(a.API, a.Surfaces.Inbox)
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) {
		if !shell.Sees(ctx, "inbox.read") {
			return
		}
		c := a.Surfaces.Inbox.Counts(ctx)
		s.Counts["inbox"], s.Counts["needs"] = c.Unread, c.Needs
	}))
	a.background(ctx, func(ctx context.Context) { a.Surfaces.Inbox.Run(ctx, 30*time.Second) })

	keyring := vault.NewKeyring(vault.KeyPath(a.Config.DataDir))
	a.Surfaces.Stash = vault.New(a.Store, keyring, now, os.Getenv)
	vault.Register(a.API, a.Surfaces.Stash, a.Auth, func(ctx context.Context) time.Duration {
		return time.Duration(a.Settings.Int(ctx, "stash.revealMinutes")) * time.Minute
	}, now)
	a.Shell.Add(count("vault", "stash.read", a.Surfaces.Stash.Count))

	a.wireAsks(ctx, now)
	a.Surfaces.SendLimits = sendlimits.New(a.Store.Q, a.sendLimits, now)
	sendlimits.Register(a.API, a.Surfaces.SendLimits)
	a.wireSignIn(ctx, now)

	a.Surfaces.Webhooks = webhooks.New(a.Store.Q, stash.New(a.Surfaces.Stash), webhooks.NewHTTP(webhooks.AllowedAddr), now)
	webhooks.Register(a.API, a.Surfaces.Webhooks)
	a.background(ctx, func(ctx context.Context) { a.Surfaces.Webhooks.Run(ctx, webhookEvery) })

	if a.Network != nil {
		a.Network.SetSecrets(stash.New(a.Surfaces.Stash))
	}
	a.Surfaces.Wallet = wallet.New(a.Store, now)
	a.Surfaces.Wallet.SetSecrets(stash.NewShown(a.Surfaces.Stash))
	wallet.Register(a.API, a.Surfaces.Wallet, wallet.Auth{SignIns: a.Auth, Now: now, Window: func(ctx context.Context) time.Duration {
		return time.Duration(a.Settings.Int(ctx, "stash.revealMinutes")) * time.Minute
	}})
	a.Shell.Add(count("wallet", "wallet.read", a.Surfaces.Wallet.NeedsCount))

	if err := a.wireBackups(ctx, now); err != nil {
		return err
	}
	window := func(ctx context.Context) time.Duration {
		return time.Duration(a.Settings.Int(ctx, "stash.revealMinutes")) * time.Minute
	}

	a.Surfaces.Admin = admin.New(admin.Options{DB: a.Store.DB, Q: a.Store.Q, DataDir: a.Config.DataDir, Version: Version, Now: now, Probe: doctor.Host(), Phone: a.phoneCheck, PhoneBackup: a.phoneBackupCheck, AppCopies: a.appCopyCheck, NoBackup: a.noBackupCheck, Secrets: a.Settings.SecretKeys(), Forget: a.forgetAgents, Ended: a.Auth.Ended})
	linkAssets, err := assets.Open(assets.Options{Dir: filepath.Join(a.Config.DataDir, "link-assets"), Now: now})
	if err != nil {
		return err
	}
	keeper := link.NewKeeper(a.Store.Q, stash.New(a.Surfaces.Stash), nil, now)
	keeper.Owed = a.Stats.Owes
	a.Surfaces.Link = link.New(link.Options{
		Q:        a.Store.Q,
		Root:     link.RootKey(),
		Fetch:    portal.New(now),
		Identity: keeper,
		Assets:   linkAssets,
		Switches: func(ctx context.Context) link.Switches {
			return link.Switches{
				Enabled: !a.Config.AppLinkOff,
				Portal:  a.Settings.Get(ctx, "link.portal"),
			}
		},
		Now:    now,
		Log:    a.Log,
		Counts: a.statisticsOn,
		IDChanged: func(ctx context.Context) {
			if a.Surfaces.Tickets != nil {
				a.Surfaces.Tickets.IDChanged(ctx)
			}
		},
	})
	a.Surfaces.Tickets = tickets.New(tickets.Options{Store: a.Store, Link: a.Surfaces.Link.Tickets(), Held: a.heldBack, Unseen: a.supportUnseen, Checks: a.topicChecks, Version: Version, Now: now, Log: a.Log})
	tickets.Register(a.API, a.Surfaces.Tickets)
	a.Shell.Add(shell.SourceFunc(a.helpCount))
	link.Register(a.API, a.Surfaces.Link, link.Auth{SignIns: a.Auth, Window: window})
	a.Shell.Add(count("news", "link.read", func(ctx context.Context) int { return a.Surfaces.Link.News(ctx, "", link.FilterAll).Unread }))

	a.Surfaces.Admin.MayReset(func(ctx context.Context) error {
		if a.tunnel != nil && a.tunnel.On(ctx) {
			return api.Coded(http.StatusConflict, "tunnel", "disconnect the Cloudflare tunnel first, or what Popcan made there stays in your account")
		}
		more, err := a.joinedMachines(ctx)
		if err == nil && more {
			err = api.Coded(http.StatusConflict, "machines", "remove your other servers first, or they go on for a Popcan that is gone and nobody can stop what runs there")
		}
		return err
	})
	a.Surfaces.Admin.OnReset(func(ctx context.Context) error {
		a.Settings.Forget()
		a.earlier.forget()
		if e := a.serverSide.engine; e != nil {
			if err := e.reset(); err != nil {
				a.Log.Error("the server apps stay", "err", err)
				return err
			}
		}
		// The database is empty already; this tells what still works for the apps, such as their port.
		if err := a.Settings.Reset(ctx, serverapps.Setting); err != nil {
			return err
		}
		if a.Agents.Skills != nil {
			if err := a.Agents.Skills.DropServerFiles(); err != nil {
				return err
			}
		}
		if a.tunnel != nil {
			a.tunnel.Forget()
		}
		var spoken error
		if a.localSpeech != nil {
			spoken = a.localSpeech.Forget(ctx)
		}
		if a.Agents.External != nil {
			if err := a.Agents.External.Reset(ctx); err != nil {
				a.Log.Warn("external agents were not removed", "error", err)
			}
		}
		if a.Agents.Assets != nil {
			if err := a.Agents.Assets.Reset(); err != nil {
				return err
			}
		}
		if err := a.machines.service.Forget(ctx); err != nil {
			return err
		}
		if err := errors.Join(spoken, a.Surfaces.Link.Forget(ctx), a.Stats.Forget(ctx)); err != nil {
			return err
		}
		if err := errors.Join(keyring.Forget(), a.Surfaces.Backups.Forget(), a.Surfaces.Own.Forget(), a.serverLog.Forget()); err != nil {
			return err
		}
		a.Log.Info("popcan was reset; open the new setup link")
		return a.PrintLink(ctx, os.Stdout, auth.PurposeSetup)
	})
	a.Surfaces.Admin.SetRestart(admin.Restart{Possible: a.restartable, Busy: a.restartBusy, Do: a.restart, Stopped: a.stoppedHalfway})
	admin.Register(a.API, a.Surfaces.Admin, a.Auth, window)
	a.Shell.Add(shell.SourceFunc(a.recentTasks))
	a.Shell.Add(shell.SourceFunc(func(ctx context.Context, s *shell.Status) {
		s.LowSpace = lowSpace(s.DiskBytes, s.FreeBytes, a.Settings.Int(ctx, "retention.diskPercent"))
		s.Look = a.Settings.Get(ctx, "appearance.look")
		s.Prefs = map[string]string{}
		for _, k := range panelPrefs {
			s.Prefs[k] = a.Settings.Get(ctx, k)
		}
	}))

	a.Surfaces.Home = home.New(a.Store, a.Log)
	a.Surfaces.Home.AddBuiltin(home.InboxSource(func(ctx context.Context) home.InboxCounts {
		c := a.Surfaces.Inbox.Counts(ctx)
		return home.InboxCounts{Needs: c.Needs, Unread: c.Unread}
	}))
	a.Surfaces.Home.AddBuiltin(home.BackupSource(a.backupFacts))
	a.Surfaces.Home.AddBuiltin(home.WalletSource(a.Surfaces.Wallet.NeedsCount))
	a.Surfaces.Home.AddBuiltin(home.NewsSource(func(ctx context.Context) home.NewsFacts {
		n := a.Surfaces.Link.News(ctx, "", link.FilterAll)
		f := home.NewsFacts{Off: n.Off, Unread: n.Unread}
		if len(n.Items) > 0 {
			f.Title, f.At = n.Items[0].Title, n.Items[0].PublishAt
		}
		return f
	}))
	a.Surfaces.Home.AddBuiltin(home.PanelSource())
	a.Surfaces.Home.SetServer(host.New(host.OS{}, a.Config.DataDir, now))
	home.Register(a.API, a.Surfaces.Home)

	a.Surfaces.Contacts = contacts.New(a.Store, now)
	a.Surfaces.Contacts.SetSettings(a.Settings.Get)
	contacts.Register(a.API, a.Surfaces.Contacts)
	a.Surfaces.Calendar = calendar.New(a.Store, now, time.LoadLocation)
	calendar.Register(a.API, a.Surfaces.Calendar)
	a.wireBookings(now)
	a.wireComms(ctx)
	return nil
}

func (a *App) background(ctx context.Context, run func(context.Context)) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	go func() {
		defer close(done)
		run(ctx)
	}()
	a.closers = append(a.closers, func() error {
		cancel()
		<-done
		return nil
	})
}
