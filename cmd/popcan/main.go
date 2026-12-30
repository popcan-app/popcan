package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/popcan-app/popcan/internal/apigen"
	"github.com/popcan-app/popcan/internal/app"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/backup/sftp"
	"github.com/popcan-app/popcan/internal/coldmem"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/doctor"
	"github.com/popcan-app/popcan/internal/exits/openvpn"
	"github.com/popcan-app/popcan/internal/home/host"
	"github.com/popcan-app/popcan/internal/memlimit"
	"github.com/popcan-app/popcan/internal/phonefit"
	"github.com/popcan-app/popcan/internal/release/signed"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverlog"
	"github.com/popcan-app/popcan/internal/sidecar"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/tunnel/fence"
	"github.com/popcan-app/popcan/internal/volcopy"
)

const usage = `popcan: a virtual phone on your own server that runs Android apps

Usage:
  popcan server          run the server (POPCAN_DATA, POPCAN_LISTEN)
  popcan sidecar         serve a device's sockets (inside its sidecar container)
  popcan sidecar copy [-clean] SRC DST
                         copy a data volume as root (snapshots)
  popcan sidecar fence   hand the tunnel's helper to the server (inside its container)
  popcan sidecar restic ARGS
                         run restic on a backup area (inside its container)
  popcan sidecar sftp FILE
                         carry restic's SFTP over SSH (inside the same container)
  popcan sidecar folders JOB
                         work on the folders of server apps (inside their engine)
  popcan sidecar fit JOB
                         make a phone's data fit the other processor (inside a helper container)
  popcan sidecar trial JOB
                         end the trial of a phone that moved (inside a helper container)
  popcan sidecar cold    move cold memory of a phone to zram (inside a helper container)
  popcan sidecar carry give|take [-socket FILE] [DATABASE FOLDER...]
                         one side of a copy between machines (in its container)
  popcan sidecar carry compare [-contents] DIR DIR
                         say what differs between two folders
  popcan helper          serve the main machine of a Popcan elsewhere
  popcan helper join ADDRESS CODE
  popcan helper address ADDRESS
                         make this machine one of the Popcan at ADDRESS
  popcan shelf export [--deleted] FOLDER
                         write the backups of the main machine that lie here into a folder
  popcan shelf allow     let this machine become the main one within a day, with backups on it
  popcan pack check [--static] [--community] [--against DIR] [--json] FOLDER...
                         check packs people share; without --static their code runs in containers
  popcan pack schema     print the JSON Schema of pack.yaml
  popcan doctor          check the host for what devices need
  popcan setup-link      print a new one-time link to create the owner
  popcan recover-link    print a one-time link to set a new password
  popcan take-back --the-other-is-off
                         make this server the main one again after a move, when the other one is lost
  popcan openapi         print the OpenAPI document
  popcan openapi-ts      print the typed TypeScript client
  popcan compose-fields  print the fields of a compose file for the panel
  popcan version         print the version
  popcan release         print what this version was tried with
  popcan release find IMAGE
                         check who built an image of Popcan and print it by its digest
`

func main() {
	if openvpn.IsChild() {
		os.Exit(openvpn.Child())
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "popcan:", err)
		if errors.Is(err, signed.ErrRefused) {
			os.Exit(exitRefused)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	cmd := "help"
	if len(args) > 0 {
		cmd = args[0]
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	switch cmd {
	case "version":
		_, err := fmt.Fprintln(stdout, app.Version)
		return err
	case "help", "-h", "--help":
		_, err := fmt.Fprint(stdout, usage)
		return err
	case "openapi", "openapi-ts":
		a, err := app.Build(ctx, config.Config{DataDir: os.TempDir(), Listen: config.DefaultListen}, ":memory:", store.NopLogger())
		if err != nil {
			return err
		}
		defer a.Close()
		spec, err := json.MarshalIndent(a.API.API.OpenAPI(), "", "  ")
		if err != nil {
			return err
		}
		if cmd == "openapi-ts" {
			if spec, err = apigen.Generate(spec); err != nil {
				return err
			}
		} else {
			spec = append(spec, '\n')
		}
		_, err = stdout.Write(spec)
		return err
	case "compose-fields":
		fields, err := compose.PanelFields()
		if err != nil {
			return err
		}
		_, err = stdout.Write(fields)
		return err
	case "release":
		return runRelease(ctx, args[1:], stdout)
	case "sidecar":
		return runSidecar(ctx, args[1:], stdout, stderr, log)
	case "helper":
		return runHelper(ctx, args[1:], stdout, log)
	case "shelf":
		return runShelf(ctx, args[1:], stdout)
	case "pack":
		return runPack(ctx, args[1:], stdout, stderr)
	case "server", "doctor", "setup-link", "recover-link", "take-back":
	default:
		_, _ = fmt.Fprint(stderr, usage)
		return fmt.Errorf("unknown command %q", cmd)
	}
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	if cmd == "doctor" {
		backups, err := app.DoctorBackups(ctx, cfg, time.Now)
		if err != nil {
			backups = doctor.Result{ID: "no-backup", Status: doctor.Warn, Detail: "the backups could not be looked at: " + err.Error()}
		}
		if backups.Detail == "" {
			return doctor.Run(ctx, doctor.Host(), stdout)
		}
		return doctor.Run(ctx, doctor.Host(), stdout, backups)
	}
	if err := app.EnsureDataDir(cfg); err != nil {
		return err
	}
	switch cmd {
	case "take-back":
		if len(args) != 2 || args[1] != "--the-other-is-off" {
			return errors.New("two main servers would work with one phone and the same accounts; turn the other server off for good, then run: popcan take-back --the-other-is-off")
		}
		return app.TakeBack(cfg, stdout)
	case "setup-link":
		return app.PrintLink(ctx, cfg, stdout, auth.PurposeSetup)
	case "recover-link":
		return app.PrintLink(ctx, cfg, stdout, auth.PurposeRecover)
	}
	if aside, err := app.Aside(ctx, cfg, log); aside {
		return err
	}
	// Before a waiting restore, the log or anything else of the former owner is opened.
	if err := app.FinishErase(ctx, cfg, log); err != nil {
		return err
	}
	written, err := serverlog.Open(cfg.DataDir)
	if err != nil {
		log.Warn("the log is not kept for the panel", "err", err)
	} else {
		defer written.Close()
		log = slog.New(written.Handler(log.Handler()))
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	opts := []app.Option{app.WithStop(stop), app.WithLog(written)}
	madeAt := app.RestoredFrom(cfg.DataDir)
	if id, err := backup.ApplyPending(cfg.DataDir); err != nil {
		return err
	} else if id != "" {
		log.Info("restored a backup", "backup", id)
		opts = append(opts, app.WithRestored(madeAt))
	}
	opts = append(opts, app.WithScriptContainer(os.Getenv("TZ")))
	limitServerMemory(log)
	a, err := app.Build(ctx, cfg, cfg.DatabasePath(), log, opts...)
	if err != nil {
		return err
	}
	defer a.Close()
	if err := a.EnsureSetupLink(ctx, stdout); err != nil {
		return err
	}
	return a.Serve(ctx)
}

func runSidecar(ctx context.Context, args []string, stdout, stderr io.Writer, log *slog.Logger) error {
	if len(args) > 0 && args[0] == "copy" {
		fs := flag.NewFlagSet("copy", flag.ContinueOnError)
		fs.SetOutput(stderr)
		clean := fs.Bool("clean", false, "empty the destination first")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 2 {
			return errors.New("usage: popcan sidecar copy [-clean] SRC DST")
		}
		st, err := volcopy.Copy(fs.Arg(0), fs.Arg(1), *clean)
		if err != nil {
			return err
		}
		return json.NewEncoder(stdout).Encode(st)
	}
	if len(args) == 1 && args[0] == "fence" {
		return fence.Inside(ctx, os.Stdin, os.Stdout)
	}
	if len(args) == 2 && args[0] == "fence" && args[1] == "proxy" {
		return fence.Proxy(ctx, os.Stdin, os.Stdout)
	}
	if len(args) > 1 && args[0] == "restic" {
		return runRestic(args[1:])
	}
	if len(args) > 0 && args[0] == "sftp" {
		return sftp.Helper(ctx, args[1:], os.Stdin, stdout, stderr)
	}
	if len(args) == 2 && args[0] == "folders" {
		j, err := folders.Decode(args[1])
		if err != nil {
			return err
		}
		return json.NewEncoder(stdout).Encode(folders.Run(j))
	}
	if len(args) == 2 && args[0] == "fit" {
		j, err := phonefit.Decode(args[1])
		if err != nil {
			return err
		}
		return json.NewEncoder(stdout).Encode(phonefit.Run(phonefit.Data, phonefit.Kept, j))
	}
	if len(args) == 2 && args[0] == "trial" {
		return docker.EndTrial(ctx, args[1], log)
	}
	if len(args) == 1 && args[0] == "cold" {
		return coldmem.Serve(ctx, os.Stdin, stdout, coldmem.ThisHost())
	}
	if len(args) > 1 && args[0] == "carry" {
		return runCarry(ctx, args[1:], stdout, stderr, log)
	}
	cfg, err := sidecar.ParseFlags(args, stderr)
	if err != nil {
		return err
	}
	return sidecar.Run(ctx, cfg, sidecar.AbstractDialer{}, log)
}

func limitServerMemory(log *slog.Logger) {
	var ram int64
	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		ram, _, _ = host.ParseMem(b)
	}
	limit := memlimit.Server(ram, memlimit.Cgroup(os.ReadFile, "/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"))
	if limit > 0 {
		debug.SetMemoryLimit(limit)
		log.Info("go memory limit", "mib", limit>>20)
	}
}
