package osupdates

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	lookEvery = 10 * time.Minute
	listEvery = 24 * time.Hour
	listAgain = time.Hour
	maxKept   = 32 << 20
	maxTold   = 2000
	// takesUp is how long root may take to begin with a wish before it counts as lost.
	takesUp = 2 * time.Minute
)

// What keeps a machine from a restart, and what one would cut.
const (
	BusyBackup = "backup"
	BusyPhone  = "phone"
	BusyMove   = "move"
	BusyApps   = "apps"
	BusyDisks  = "disks"
	UsedPhone  = "phone-in-use"
	UsedCall   = "call"
	UsedChats  = "chats"
	UsedRuns   = "runs"
)

var hard = []string{BusyBackup, BusyPhone, BusyMove, BusyApps, BusyDisks}

var (
	ErrNoMachine = errors.New("osupdates: there is no such machine")
	ErrNoRoot    = errors.New("osupdates: nothing on this machine takes care of its updates")
	ErrAway      = errors.New("osupdates: the machine is away")
	ErrDoing     = errors.New("osupdates: the machine is at it already")
	ErrBusy      = errors.New("osupdates: work is going on that this would break")
	ErrUsed      = errors.New("osupdates: something would be cut off")
	ErrNothing   = errors.New("osupdates: nothing waits")
)

// Machine is one Popcan runs on. System is nil while its root said nothing.
type Machine struct {
	ID, Name string
	Main     bool
	Away     bool
	Phone    bool
	System   *wire.System
}

type SystemUpdate struct {
	Name  string   `json:"name"`
	From  string   `json:"from"`
	To    string   `json:"to"`
	Holes []string `json:"holes" doc:"Known holes the version here has and the new one closes, as CVE-2026-1; at most 50"`
	// Kernel is the one a restart installs.
	Kernel bool `json:"kernel" doc:"It is installed by a restart and not by the update. Alpine lists no holes for it"`
}

type SystemWork struct {
	Do      string `json:"do" enum:"look,update,restart"`
	Code    string `json:"code,omitempty" enum:"ok,offline,unwell,disk-full,boot-full,no-kernel,failed,went-back,cut-off,no-way-back,lost" doc:"Absent while it goes on. offline: Alpine did not answer; unwell: the machine did not work before, so nothing was changed; no-kernel: the new kernel cannot run a phone, so the one of before stays; went-back: the machine did not work with the new files and has those of before; cut-off: the machine was restarted in the middle; lost: nobody on the machine took it up"`
	EndedAt int64  `json:"endedAt,omitempty" doc:"In Unix seconds"`
}

type SystemBack struct {
	What string `json:"what" doc:"packages, or the version of the kernel the machine did not work with"`
	At   int64  `json:"at" doc:"In Unix seconds"`
}

type SystemMachine struct {
	Machine   string         `json:"machine" doc:"Its id among the servers; empty for the only one"`
	Name      string         `json:"name" doc:"The owner's word for it; empty for the only one"`
	Main      bool           `json:"main" doc:"Popcan runs on this one"`
	State     string         `json:"state" enum:"works,away,unknown" doc:"unknown: nothing on the machine tells about its system, for example because it was set up by an older version"`
	Alpine    string         `json:"alpine" doc:"The release, as 3.25.1"`
	Kernel    string         `json:"kernel" doc:"The kernel that runs"`
	CheckedAt int64          `json:"checkedAt" doc:"When Alpine was asked and answered last, in Unix seconds; 0 for never"`
	FailedAt  int64          `json:"failedAt,omitempty" doc:"When Alpine did not answer, if that was later"`
	Updates   []SystemUpdate `json:"updates"`
	Holes     int            `json:"holes" doc:"Known holes that the updates close"`
	Restart   string         `json:"restart,omitempty" enum:"kernel,modules,programs" doc:"Why a restart is due: a new kernel waits; the kernel that runs can load no more modules; some programs still run with files of before"`
	Setup     string         `json:"setup,omitempty" enum:"files,parts,settings" doc:"Why setup.sh has to run there once more. files: Popcan's own files on the machine do not come with an update yet, so they may be older than Popcan; parts: a package or a service is missing that Popcan needs; settings: new ones came with an update and count only after the setup or a restart"`
	Quiet     bool           `json:"quiet" doc:"A restart waits until nobody uses the machine"`
	Doing     string         `json:"doing,omitempty" enum:"look,update,restart,settle" doc:"settle is the look whether the machine works after a restart, at most ten minutes"`
	Last      *SystemWork    `json:"last,omitempty"`
	Back      *SystemBack    `json:"back,omitempty" doc:"When the machine went back to the files of before for the last time"`
	Busy      []string       `json:"busy" enum:"backup,phone,move,apps,disks,phone-in-use,call,chats,runs" doc:"The first five have to end before an update or a restart; the others would be cut off by a restart now"`
}

type SystemUpdates struct {
	Machines []SystemMachine `json:"machines"`
	ListedAt int64           `json:"listedAt" doc:"When Alpine's list of closed holes was read, in Unix seconds; 0 for never, and then no update names a hole"`
}

type Options struct {
	// Here is what root of this machine says, Machines all of them once there are several.
	Here     func() *wire.System
	Machines func(ctx context.Context) ([]Machine, error)
	// TellHere and Tell give root a wish.
	TellHere func(w wire.SystemWish) error
	Tell     func(ctx context.Context, machine string, w wire.SystemWish) error
	Busy     func(ctx context.Context, m Machine) []string
	// Soon asks for the job that restarts machines once nobody uses them.
	Soon   func(ctx context.Context) error
	Notice func(ctx context.Context, title, body string) error
	// File keeps Alpine's list and what the owner was told.
	File   string
	Client *http.Client
	Now    func() time.Time
	Log    *slog.Logger

	address string
}

type wished struct {
	do     wire.SystemDo
	number int64
	at     time.Time
}

type Service struct {
	o    Options
	kick chan struct{}

	mu     sync.Mutex
	kept   kept
	tried  time.Time
	quiet  map[string]bool
	wishes map[string]wished
	number int64
}

type list struct {
	At     int64  `json:"at"`
	Closed closed `json:"closed"`
}

type kept struct {
	Lists map[string]list `json:"lists"`
	Told  []string        `json:"told"`
}

func New(o Options) *Service {
	if o.Client == nil {
		o.Client = newClient()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.address == "" {
		o.address = listAddress
	}
	s := &Service{o: o, kick: make(chan struct{}, 1), quiet: map[string]bool{}, wishes: map[string]wished{}}
	s.kept = s.load()
	return s
}

func (s *Service) load() kept {
	k := kept{}
	if f, err := os.Open(s.o.File); err == nil {
		if json.NewDecoder(io.LimitReader(f, maxKept)).Decode(&k) != nil {
			k = kept{}
		}
		_ = f.Close()
	}
	if k.Lists == nil {
		k.Lists = map[string]list{}
	}
	return k
}

func (s *Service) save() {
	s.mu.Lock()
	b, err := json.Marshal(s.kept)
	s.mu.Unlock()
	if err == nil {
		var tmp *os.File
		if tmp, err = os.CreateTemp(filepath.Dir(s.o.File), ".system-updates-*"); err == nil {
			_, err = tmp.Write(b)
			if err = errors.Join(err, tmp.Close()); err == nil {
				err = os.Rename(tmp.Name(), s.o.File)
			}
			if err != nil {
				_ = os.Remove(tmp.Name())
			}
		}
	}
	if err != nil {
		s.o.Log.Warn("what is known of Alpine's updates was not kept", "err", err)
	}
}

// Forget begins anew. The list of closed holes says nothing of the owner, but it is read again.
func (s *Service) Forget() error {
	s.mu.Lock()
	s.kept, s.tried = kept{Lists: map[string]list{}}, time.Time{}
	clear(s.quiet)
	s.mu.Unlock()
	if err := os.Remove(s.o.File); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Service) machines(ctx context.Context) ([]Machine, error) {
	all, err := s.o.Machines(ctx)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		all = []Machine{{Main: true, Phone: true}}
	}
	for i := range all {
		if all[i].Main {
			all[i].System = s.o.Here()
		}
	}
	return all, nil
}

func (s *Service) machine(ctx context.Context, id string) (Machine, error) {
	all, err := s.machines(ctx)
	if err != nil {
		return Machine{}, err
	}
	for _, m := range all {
		if m.ID == id || id == "" && m.Main {
			return m, nil
		}
	}
	return Machine{}, ErrNoMachine
}

func (s *Service) State(ctx context.Context) (SystemUpdates, error) {
	all, err := s.machines(ctx)
	if err != nil {
		return SystemUpdates{}, err
	}
	out := SystemUpdates{Machines: []SystemMachine{}}
	for _, m := range all {
		v, at := s.view(ctx, m)
		out.Machines = append(out.Machines, v)
		if out.ListedAt == 0 || at < out.ListedAt {
			out.ListedAt = at
		}
	}
	return out, nil
}

func (s *Service) view(ctx context.Context, m Machine) (v SystemMachine, listed int64) {
	v = SystemMachine{Machine: m.ID, Name: m.Name, Main: m.Main, State: "works", Updates: []SystemUpdate{}, Busy: s.o.Busy(ctx, m)}
	if v.Busy == nil {
		v.Busy = []string{}
	}
	if m.Away {
		v.State = "away"
	}
	if m.System == nil {
		if !m.Away {
			v.State = "unknown"
		}
		return v, 0
	}
	y := m.System
	v.Alpine, v.Kernel, v.CheckedAt, v.FailedAt = y.Alpine, y.Kernel, y.Checked, y.Failed
	s.mu.Lock()
	known := s.kept.Lists[branchOf(y.Alpine)]
	v.Quiet = s.quiet[m.ID]
	last, wished := s.wishes[m.ID]
	s.mu.Unlock()
	all := []string{}
	for _, p := range y.Packages {
		u := SystemUpdate{Name: p.Name, From: p.From, To: p.To, Holes: known.Closed.closes(p), Kernel: p.Name == Kernel}
		all = append(all, u.Holes...)
		v.Updates = append(v.Updates, u)
	}
	slices.Sort(all)
	v.Holes = len(slices.Compact(all))
	switch {
	case y.Restart == "kernel":
		v.Restart = "modules"
	case kernelOf(y) != "":
		v.Restart = "kernel"
	case y.Restart != "":
		v.Restart = "programs"
	}
	switch y.Setup {
	case wire.SetupNone:
	case wire.SetupParts, wire.SetupSettings:
		v.Setup = y.Setup
	default:
		v.Setup = "files"
	}
	if y.BackAt > 0 {
		v.Back = &SystemBack{What: y.Back, At: y.BackAt}
	}
	if slices.Contains([]string{"look", "update", "restart", "settle"}, y.Doing) {
		v.Doing = y.Doing
	}
	switch {
	case wished && last.number != y.Number:
		// Root did not take it up yet. After a while it never will.
		if s.o.Now().Sub(last.at) < takesUp {
			v.Doing = string(last.do)
		} else {
			v.Last = &SystemWork{Do: string(last.do), Code: "lost", EndedAt: last.at.Unix()}
		}
	case y.Number > 0 && codeOf(y.Did, y.Ended):
		v.Last = &SystemWork{Do: string(y.Did), Code: y.Ended, EndedAt: y.EndedAt}
	}
	return v, known.At
}

func codeOf(do wire.SystemDo, ended string) bool {
	return slices.Contains([]wire.SystemDo{wire.SystemLook, wire.SystemUpdate, wire.SystemRestart}, do) &&
		slices.Contains([]string{"ok", "offline", "unwell", "disk-full", "boot-full", "no-kernel", "failed", "went-back", "cut-off", "no-way-back"}, ended)
}

func kernelOf(y *wire.System) string {
	for _, p := range y.Packages {
		if p.Name == Kernel {
			return p.To
		}
	}
	return ""
}

func (s *Service) wish(ctx context.Context, m Machine, do wire.SystemDo) (int64, error) {
	s.mu.Lock()
	s.number = max(s.number+1, s.o.Now().UnixMilli())
	w := wire.SystemWish{Do: do, Number: s.number}
	s.mu.Unlock()
	tell := func() error { return s.o.Tell(ctx, m.ID, w) }
	if m.Main {
		tell = func() error { return s.o.TellHere(w) }
	}
	if err := tell(); err != nil {
		return 0, err
	}
	s.mu.Lock()
	s.wishes[m.ID] = wished{do, w.Number, s.o.Now()}
	if do == wire.SystemRestart {
		delete(s.quiet, m.ID)
	}
	s.mu.Unlock()
	s.o.Log.Info("root of a machine was asked", "for", string(do), "machine", m.ID)
	return w.Number, nil
}

// free is the machine, when it can be asked for something now.
func (s *Service) free(ctx context.Context, id string) (Machine, SystemMachine, error) {
	m, err := s.machine(ctx, id)
	if err != nil {
		return m, SystemMachine{}, err
	}
	v, _ := s.view(ctx, m)
	switch {
	case v.State == "away":
		return m, v, ErrAway
	case v.State == "unknown":
		return m, v, ErrNoRoot
	case v.Doing != "":
		return m, v, ErrDoing
	}
	return m, v, nil
}

// Look asks Alpine now, and reads its list of closed holes again.
func (s *Service) Look(ctx context.Context, id string) error {
	m, _, err := s.free(ctx, id)
	if err != nil {
		return err
	}
	if _, err := s.wish(ctx, m, wire.SystemLook); err != nil {
		return err
	}
	s.mu.Lock()
	s.tried = time.Time{}
	if l, ok := s.kept.Lists[branchOf(m.System.Alpine)]; ok {
		l.At = min(l.At, s.o.Now().Add(-listEvery).Unix())
		s.kept.Lists[branchOf(m.System.Alpine)] = l
	}
	s.mu.Unlock()
	select {
	case s.kick <- struct{}{}:
	default:
	}
	return nil
}

// Install installs what waits, but no kernel. The phone goes on.
func (s *Service) Install(ctx context.Context, id string) error {
	m, v, err := s.free(ctx, id)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(v.Updates, func(u SystemUpdate) bool { return !u.Kernel }) {
		return ErrNothing
	}
	if blocked(v.Busy) {
		return ErrBusy
	}
	_, err = s.wish(ctx, m, wire.SystemUpdate)
	return err
}

func blocked(busy []string) bool {
	return slices.ContainsFunc(busy, func(b string) bool { return slices.Contains(hard, b) })
}

// Restart restarts the machine now, with the new kernel when one waits. anyway is the owner's word that what is going on may
// be cut off.
func (s *Service) Restart(ctx context.Context, id string, anyway bool) error {
	m, v, err := s.free(ctx, id)
	switch {
	case err != nil:
		return err
	case blocked(v.Busy):
		return ErrBusy
	case len(v.Busy) > 0 && !anyway:
		return ErrUsed
	}
	_, err = s.wish(ctx, m, wire.SystemRestart)
	return err
}

// RestartQuiet restarts the machine once nobody uses it.
func (s *Service) RestartQuiet(ctx context.Context, id string) error {
	m, _, err := s.free(ctx, id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.quiet[m.ID] = true
	s.mu.Unlock()
	if err := s.o.Soon(ctx); err != nil {
		s.Quieted(m.ID)
		return err
	}
	return nil
}

// RestartNot takes back what RestartQuiet asked for, as long as the restart has not begun.
func (s *Service) RestartNot(ctx context.Context, id string) error {
	m, err := s.machine(ctx, id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	quiet := s.quiet[m.ID]
	s.mu.Unlock()
	if !quiet {
		return ErrNothing
	}
	s.Quieted(m.ID)
	return nil
}

// Quiet says that the owner still waits for this restart.
func (s *Service) Quiet(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.quiet[id]
}

// Quieted takes back that a restart waits for this machine.
func (s *Service) Quieted(id string) {
	s.mu.Lock()
	delete(s.quiet, id)
	s.mu.Unlock()
}

// Due are the machines to restart when nobody uses them: those the owner asked for, and with night those that need it. A
// kernel a machine did not work with is left to the owner. The machine Popcan runs on is the last.
func (s *Service) Due(ctx context.Context, night bool) ([]Machine, error) {
	all, err := s.machines(ctx)
	if err != nil {
		return nil, err
	}
	var out []Machine
	for _, m := range all {
		v, _ := s.view(ctx, m)
		if v.State != "works" || v.Doing != "" {
			continue
		}
		refused := v.Restart == "kernel" && v.Back != nil && v.Back.What == kernelOf(m.System)
		if v.Quiet || night && v.Restart != "" && !refused {
			out = append(out, m)
		}
	}
	slices.SortStableFunc(out, func(a, b Machine) int { return rank(a) - rank(b) })
	return out, nil
}

func rank(m Machine) int {
	if m.Main {
		return 1
	}
	return 0
}

// RestartNow restarts one of them, and answers the number to ask Ended for.
func (s *Service) RestartNow(ctx context.Context, m Machine) (int64, error) {
	if _, _, err := s.free(ctx, m.ID); err != nil {
		return 0, err
	}
	return s.wish(ctx, m, wire.SystemRestart)
}

// Ended is the code of a wish, empty while it goes on.
func (s *Service) Ended(ctx context.Context, m Machine, number int64) string {
	now, err := s.machine(ctx, m.ID)
	if err != nil || now.System == nil {
		return ""
	}
	if now.System.Number == number {
		return now.System.Ended
	}
	v, _ := s.view(ctx, now)
	if v.Last != nil && v.Last.Code == "lost" {
		return "lost"
	}
	return ""
}

// Run reads Alpine's list once a day while updates wait, and tells the owner what is new.
func (s *Service) Run(ctx context.Context) {
	for {
		s.once(ctx)
		select {
		case <-ctx.Done():
			return
		case <-s.kick:
		case <-time.After(lookEvery):
		}
	}
}

func (s *Service) once(ctx context.Context) {
	all, err := s.machines(ctx)
	if err != nil {
		return
	}
	now := s.o.Now()
	s.mu.Lock()
	rest := now.Sub(s.tried) < listAgain
	s.mu.Unlock()
	for _, m := range all {
		if m.System == nil || len(m.System.Packages) == 0 || rest {
			continue
		}
		branch := branchOf(m.System.Alpine)
		s.mu.Lock()
		old := now.Unix()-s.kept.Lists[branch].At >= int64(listEvery/time.Second)
		s.mu.Unlock()
		if branch == "" || !old {
			continue
		}
		got, err := fetchClosed(ctx, s.o.Client, s.o.address, branch)
		s.mu.Lock()
		if err == nil {
			s.kept.Lists[branch] = list{At: now.Unix(), Closed: got}
		} else {
			s.tried = now
		}
		s.mu.Unlock()
		if err != nil {
			s.o.Log.Info("Alpine's list of closed holes was not read", "err", err)
			continue
		}
		s.save()
	}
	for _, m := range all {
		s.tell(ctx, m)
	}
}

// news are what the owner has not heard of yet: a hole an update closes, a kernel, a way back.
func (s *Service) news(m Machine, v SystemMachine) (holes, kernel, back []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fresh := func(what string) []string {
		if key := m.ID + " " + what; !slices.Contains(s.kept.Told, key) {
			return []string{key}
		}
		return nil
	}
	for _, u := range v.Updates {
		for _, h := range u.Holes {
			holes = append(holes, fresh(h)...)
		}
		if u.Kernel {
			kernel = fresh(Kernel + " " + u.To)
		}
	}
	if v.Back != nil {
		back = fresh("back " + strconv.FormatInt(v.Back.At, 10))
	}
	return holes, kernel, back
}

// setupWhy is what the owner reads for a Setup.
var setupWhy = map[string]string{
	"files":            "Popcan's own files on the machine may be older than Popcan, so some things may not work, such as installing an app. After this once every update brings them along.",
	wire.SetupParts:    "This version needs a program that is not there yet, so some things may not work.",
	wire.SetupSettings: "New settings came with an update. They count after this or after a restart.",
}

func command(m Machine) string {
	if m.Main {
		return wire.SetupCommand
	}
	return wire.SetupCommand + " --helper"
}

func (s *Service) heard(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Contains(s.kept.Told, key)
}

func (s *Service) tell(ctx context.Context, m Machine) {
	if m.System == nil || m.Away {
		return
	}
	v, _ := s.view(ctx, m)
	where := "the machine"
	if m.Name != "" {
		where = m.Name
	}
	holes, kernel, back := s.news(m, v)
	say := func(told []string, title, body string) {
		if err := s.o.Notice(ctx, title, body); err != nil {
			s.o.Log.Warn("the owner was not told about updates of a machine", "err", err)
			return
		}
		s.mu.Lock()
		s.kept.Told = append(s.kept.Told, told...)
		s.kept.Told = s.kept.Told[max(0, len(s.kept.Told)-maxTold):]
		s.mu.Unlock()
		s.save()
	}
	if key := m.ID + " setup " + v.Setup; v.Setup != "" && v.Doing == "" && !s.heard(key) {
		say([]string{key}, "Popcan needs its setup once more", setupWhy[v.Setup]+" Run this as root on "+where+": "+command(m))
	}
	s.mu.Lock()
	before := len(s.kept.Told)
	s.kept.Told = slices.DeleteFunc(s.kept.Told, func(k string) bool {
		what, ok := strings.CutPrefix(k, m.ID+" setup ")
		return ok && what != v.Setup
	})
	done := len(s.kept.Told) != before
	s.mu.Unlock()
	if done {
		s.save()
	}
	if len(back) > 0 {
		what := "the updated packages"
		if v.Back.What != "packages" {
			what = "its new kernel"
		}
		say(back, "An update was taken back", "Popcan did not work on "+where+" with "+what+", so the machine went back to what it had before.")
	}
	switch {
	case len(holes) > 0:
		body := "Updates for " + where + " fix known vulnerabilities. Install them in Settings, under System; the phone goes on."
		if len(kernel) > 0 {
			body += " A new kernel waits too and needs a restart."
		}
		say(append(holes, kernel...), "Security updates wait", body)
	case len(kernel) > 0:
		say(kernel, "A new kernel waits", "It is installed with a restart of "+where+". Start that in Settings, under System, or let it happen in service time. Alpine does not say which vulnerabilities a kernel fixes.")
	}
}
