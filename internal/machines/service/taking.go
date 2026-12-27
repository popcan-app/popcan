package service

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/handover"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var _ machines.MainTaker = (*Service)(nil)

const (
	fateKnown     = "known"
	fateNewer     = "newer"
	fateElsewhere = "elsewhere"
	fateUnknown   = "unknown"
	fateMissing   = "missing"
	// fateOlder is what an app left behind when it moved to the lost server. A copy of it may be newer.
	fateOlder = "older"

	answerTake  = "take"
	answerLeave = "leave"

	kindPhone = "phone"
	kindApp   = "app"
	appThing  = "app:"

	// tellLostFor is how long the lost server is looked for, tellLostEvery how often.
	tellLostFor   = 30 * 24 * time.Hour
	tellLostEvery = 15 * time.Second
	tellLostWait  = 10 * time.Second

	maxNewer = 4 << 10
	// mostPlacement leaves room for the next ones: a machine could name the last number there is.
	mostPlacement = 1 << 62
)

// Adoption is what a machine has of an app, for the rows of server apps.
type Adoption struct {
	Machine   string
	App       string
	Placement int64
	Runs      bool
	// Plan is nil when the rows keep theirs.
	Plan *spec.Plan
	// Off says that the app is turned off first where the rows have it.
	Off bool
}

// taking is what this server, made from a backup, knows of the lost one. It lies beside the term, in no backup.
type taking struct {
	BackupAt int64 `json:"backupAt"`
	// Lost are the panels the lost server had by its own word, Named those its machines remember, Heard where one answered.
	Lost  []string `json:"lost"`
	Named []string `json:"named,omitempty"`
	Heard []string `json:"heard,omitempty"`
	// Machines are those of the backup. One that is removed since does not count any more.
	Machines []string `json:"machines"`
	Phone    thing    `json:"phone"`
	Apps     []thing  `json:"apps"`

	// Since is the owner's word, 0 before it.
	Since int64 `json:"since"`
	Left  bool  `json:"left"`
	// Compared has the machines whose things were looked at after that word. Only those get orders.
	Compared map[string][]finding `json:"compared"`
	// Obeys are those that said the term of this server back.
	Obeys map[string]bool `json:"obeys"`
	// Missing has the answers about what no machine has.
	Missing map[string]string `json:"missing"`
	// Told are the apps of which the owner knows that no copy is left.
	Told []string `json:"told,omitempty"`
	// Bring are the apps that come back one after another by one word of the owner.
	Bring []bringing `json:"bring,omitempty"`
	// Asked are the apps of which the owner knows that he has to choose, Kept his answers that wait for their turn.
	Asked []string `json:"asked,omitempty"`
	Kept  []kept   `json:"kept,omitempty"`
	// PhoneRan says that the phone ran since, so nobody waits for it any more.
	PhoneRan bool `json:"phoneRan,omitempty"`
}

// thing is a phone or an app as the backup has it. Machine is empty for the lost server.
type thing struct {
	ID        string `json:"id"`
	Title     string `json:"title,omitempty"`
	Machine   string `json:"machine"`
	Placement int64  `json:"placement"`
	// Is is the name of the data of the phone, or the hash of the plan. Without it there is nothing.
	Is string `json:"is"`
	// Sides are the machines that kept an older one.
	Sides map[string]oldSide `json:"sides,omitempty"`
}

// oldSide is what a thing left behind when it moved away at At.
type oldSide struct {
	Placement int64 `json:"placement"`
	At        int64 `json:"at"`
}

type finding struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	Title     string `json:"title,omitempty"`
	Fate      string `json:"fate"`
	Answer    string `json:"answer,omitempty"`
	Placement int64  `json:"placement"`
	Is        string `json:"is"`
	Runs      bool   `json:"runs"`
	// Owes says that it is to be turned off there, because the owner took another one.
	Owes bool `json:"owes,omitempty"`
	// At is when an older one was left behind.
	At int64 `json:"at,omitempty"`
}

// leave is for one beside the one that was taken. The owner may still take it instead.
func (f *finding) leave() { f.Fate, f.Answer, f.Owes = fateElsewhere, answerLeave, true }

func (f finding) open() bool { return f.Fate != fateKnown && f.Fate != fateOlder && f.Answer == "" }

func (f finding) counts() bool { return f.Fate == fateKnown || f.Answer == answerTake }

// compare says what a machine has beside what the backup has.
func (t *taking) compare(machine string, held wire.Held, phone string) []finding {
	out := []finding{}
	add := func(kind, id, is string, placement int64, runs bool, was thing) {
		f := finding{Kind: kind, ID: id, Title: was.Title, Placement: placement, Is: is, Runs: runs}
		switch old, kept := was.Sides[machine]; {
		case t.takenElsewhere(machine, kind, id):
			f.leave()
		case was.Is == "":
			f.Fate = fateUnknown
		case was.Machine == machine && was.Placement == placement && was.Is == is:
			f.Fate = fateKnown
		case was.Machine == machine:
			f.Fate = fateNewer
		case kept && old.Placement == placement && was.Machine != "" && kind == kindPhone:
			return
		case kept && old.Placement == placement && kind == kindApp:
			f.Fate, f.At = fateOlder, old.At
		default:
			f.Fate = fateElsewhere
		}
		out = append(out, f)
	}
	for _, p := range held.Phones {
		if p.ID == phone && !p.Half {
			add(kindPhone, p.ID, p.Data, p.Placement, p.State == devices.Running || p.State == devices.Starting, t.Phone)
		}
	}
	for _, a := range held.Apps {
		i := slices.IndexFunc(t.Apps, func(x thing) bool { return x.ID == a.App })
		was := thing{}
		if i >= 0 {
			was = t.Apps[i]
		}
		add(kindApp, a.App, a.Plan, a.Placement, a.State == run.Healthy || a.State == run.Starting || a.State == run.Failing, was)
	}
	return out
}

// takenElsewhere says that the owner took this thing on another machine before this one came.
func (t *taking) takenElsewhere(machine, kind, id string) bool {
	for m, list := range t.Compared {
		if m != machine && slices.ContainsFunc(list, func(f finding) bool { return f.Kind == kind && f.ID == id && f.Answer == answerTake }) {
			return true
		}
	}
	return false
}

func (t *taking) things() []thing {
	out := []thing{}
	if t.Phone.Is != "" {
		out = append(out, t.Phone)
	}
	return append(out, t.Apps...)
}

func (t *taking) kindOf(x thing) string {
	if x.ID == t.Phone.ID {
		return kindPhone
	}
	return kindApp
}

func (t *taking) clone() *taking {
	if t == nil {
		return nil
	}
	b, _ := json.Marshal(t)
	var c taking
	_ = json.Unmarshal(b, &c)
	if c.Missing == nil {
		c.Missing = map[string]string{}
	}
	if c.Compared == nil {
		c.Compared = map[string][]finding{}
	}
	if c.Obeys == nil {
		c.Obeys = map[string]bool{}
	}
	return &c
}

func (s *Service) takingFile() string { return filepath.Join(s.o.Dir, "taking.json") }

// readTaking finds out whether this server was made from a backup and has to ask before it orders anybody. It runs before
// anything else does, so that nothing of the backup begins to run.
func (s *Service) readTaking(ctx context.Context) error {
	var t *taking
	b, err := os.ReadFile(s.takingFile())
	if err == nil {
		if err = json.Unmarshal(b, &t); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	_, err = os.Stat(s.termFile())
	asks := false
	if errors.Is(err, os.ErrNotExist) {
		if asks, err = s.fromBackup(ctx); asks && err == nil && t == nil {
			t, err = s.lostOne(ctx)
		}
	}
	if err != nil {
		return err
	}
	if !asks && t != nil && t.Since == 0 {
		// The owner removed the other machines one by one instead.
		t = nil
	}
	s.mu.Lock()
	s.taking, s.asks = t.clone(), asks
	s.mu.Unlock()
	return nil
}

// beginToAsk is for a term that is there and is not one of this main key.
func (s *Service) beginToAsk(ctx context.Context) error {
	if s.asking() {
		return nil
	}
	if err := os.Remove(s.termFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return s.readTaking(ctx)
}

// fromBackup says that the rows name other machines, which a server that has no term did not take in itself.
func (s *Service) fromBackup(ctx context.Context) (bool, error) {
	if _, err := s.o.Store.Q.MachineSelf(ctx); err != nil {
		return false, ignoreNone(err)
	}
	rows, err := s.o.Store.Q.MachineList(ctx)
	return len(rows) > 1, err
}

func ignoreNone(err error) error {
	if errors.Is(missing(err), machines.ErrNotFound) {
		return nil
	}
	return err
}

// lostOne writes down what the backup says, before anything changes it.
func (s *Service) lostOne(ctx context.Context) (*taking, error) {
	q := s.o.Store.Q
	self, err := q.MachineSelf(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.MachineList(ctx)
	if err != nil {
		return nil, err
	}
	t := &taking{Phone: thing{ID: s.o.Phone}, Apps: []thing{}}
	if t.Lost, err = s.lostPanels(ctx); err != nil {
		return nil, err
	}
	if t.BackupAt = s.o.BackupAt; t.BackupAt == 0 {
		if t.BackupAt, err = q.BackupMadeAt(ctx); err != nil {
			return nil, err
		}
	}
	for _, r := range rows {
		if r.ID != self.Machine {
			t.Machines = append(t.Machines, r.ID)
		}
	}
	sides := func(name string) (map[string]oldSide, error) {
		ways, err := q.WaysBackOf(ctx, name)
		out := map[string]oldSide{}
		for _, w := range slices.Backward(ways) {
			out[w.Machine] = oldSide{w.Placement, w.LeftAt}
		}
		return out, err
	}
	if d, err := q.GetDevice(ctx, s.o.Phone); err == nil {
		t.Phone.Machine, t.Phone.Placement, t.Phone.Is = d.Machine, d.Placement, d.DataID
	} else if ignoreNone(err) != nil {
		return nil, err
	}
	if t.Phone.Sides, err = sides(phoneThing); err != nil {
		return nil, err
	}
	apps, err := q.ServerAppList(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range apps {
		if a.Plan == "" || a.State == removed {
			continue
		}
		x := thing{ID: a.ID, Title: a.Title, Machine: a.Machine, Placement: a.Placement, Is: a.Plan}
		if x.Sides, err = sides(appThing + a.ID); err != nil {
			return nil, err
		}
		t.Apps = append(t.Apps, x)
	}
	return t, s.write(t)
}

func (s *Service) write(t *taking) error {
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return put(s.takingFile(), b)
}

// change writes the state down before anybody sees it.
func (s *Service) change(f func(t *taking)) error {
	s.takes.Lock()
	defer s.takes.Unlock()
	t, _ := s.took()
	if t == nil {
		return machines.ErrTaking
	}
	t = t.clone()
	f(t)
	if err := s.write(t); err != nil {
		return err
	}
	s.mu.Lock()
	s.taking = t
	s.mu.Unlock()
	return nil
}

// took is never changed by whoever gets it: a change is made on a clone.
func (s *Service) took() (t *taking, asks bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.taking, s.asks
}

func (s *Service) asking() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.asks
}

// Asking says that this server was made from a backup and waits for its owner's word.
func (s *Service) Asking() bool { return s.asking() }

func (s *Service) mayOrder() error {
	if s.asking() {
		return machines.ErrTaking
	}
	return nil
}

// termFor is no term for a machine that this server must only ask. One that is outdated says nothing of what it has
// before it is updated, and takes no other order.
func (s *Service) termFor(id string) wire.Term {
	s.mu.Lock()
	t, f := s.taking, s.far[id]
	if s.newer.Load() {
		s.mu.Unlock()
		return wire.Term{}
	}
	term := s.self.term
	waits := t != nil && t.Since != 0 && slices.Contains(t.Machines, id) && t.Compared[id] == nil
	s.mu.Unlock()
	if waits && f != nil {
		f.mu.Lock()
		defer f.mu.Unlock()
		if !f.outdated {
			return wire.Term{}
		}
	}
	return term
}

// Held says that nobody knows yet which of several is the phone or the app, that a machine that has not come may have it, or
// that the owner has to choose between the copy of an app and what is newer. Nothing is started or put back then.
func (s *Service) Held(ctx context.Context, kind, id string) bool {
	if !s.o.On(ctx) {
		return false
	}
	t, asks := s.took()
	if asks {
		return true
	}
	if t == nil || t.Left {
		return false
	}
	if t.keeps(kind, id) {
		return true
	}
	found := false
	for _, list := range t.Compared {
		for _, f := range list {
			if f.Kind != kind || f.ID != id {
				continue
			}
			if f.open() {
				return true
			}
			found = found || f.counts()
		}
	}
	if found {
		return false
	}
	if kind == kindApp {
		x, ok := t.app(id)
		if !ok {
			return false
		}
		c, err := s.chanceOf(ctx, t, x, false)
		w := c.word()
		return err != nil || w != copyMay && w != copyLeft
	}
	return t.Missing[kind+":"+id] == "" && !s.allCame(ctx, t)
}

func (s *Service) allCame(ctx context.Context, t *taking) bool {
	for _, id := range t.Machines {
		if t.Compared[id] == nil && !s.gone(ctx, id) {
			return false
		}
	}
	return true
}

func (s *Service) gone(ctx context.Context, id string) bool {
	_, err := s.o.Store.Q.MachineGet(ctx, id)
	return errors.Is(missing(err), machines.ErrNotFound)
}

func (s *Service) Taking(ctx context.Context) (machines.MainTaking, error) {
	out := machines.MainTaking{State: "none", Machines: []machines.MainFound{}, Things: []machines.MainFinding{}, Lost: []string{}, Stores: []machines.MainStore{}}
	t, asks := s.took()
	if t == nil {
		return out, nil
	}
	if _, err := s.up(ctx); err != nil {
		return out, err
	}
	now := t
	t = t.clone()
	me := s.me()
	out.State, out.Machine, out.BackupAt = "takes", me.id, t.BackupAt
	switch {
	case asks:
		out.State = "asks"
	case t.Left:
		out.State = "left"
	}
	if row, err := s.o.Store.Q.MachineGet(ctx, me.id); err == nil {
		out.Name = row.Name
	}
	at := s.addresses(ctx).Panel
	if asks && s.o.Comes != nil {
		if to := s.o.Comes(ctx); to != "" {
			at = to
		}
	}
	if at != "" {
		out.Command = "sudo popcan-address " + strings.TrimRight(at, "/")
	}
	if m, err := s.o.Store.Q.MachineMain(ctx); err == nil && !asks {
		out.Heard = m.Way == "loss" && m.ToldAt != 0
	}
	own := s.ownPanels(ctx)
	out.Lost = slices.DeleteFunc(s.lostAt(ctx, t), func(a string) bool { return slices.Contains(own, a) })
	rows := []db.Machine{}
	var err error
	if !t.Left {
		rows, err = s.o.Store.Q.MachineList(ctx)
	}
	if err != nil {
		return out, err
	}
	all := true
	for _, r := range rows {
		if !slices.Contains(t.Machines, r.ID) {
			continue
		}
		f, err := s.farOf(r)
		if err != nil {
			return out, err
		}
		x := machines.MainFound{Machine: r.ID, Name: r.Name, State: "here"}
		_, away := s.heard(r.ID)
		f.mu.Lock()
		held, theirs := f.said.Facts.Held, f.said.Facts.Term
		switch {
		case t.Obeys[r.ID]:
			x.State = "taken"
		case away:
			x.State = "away"
		case f.outdated:
			x.State, x.Code = "refuses", "outdated"
		case asks && t.later(me, theirs):
			x.State, x.Code = "refuses", "term"
		}
		f.mu.Unlock()
		all = all && x.State == "taken"
		if t.Compared[r.ID] == nil && held != nil {
			t.Compared[r.ID] = t.compare(r.ID, *held, s.o.Phone)
		}
		out.Machines = append(out.Machines, x)
	}
	if all && out.State == "takes" {
		out.State = "taken"
	}
	for _, id := range t.Machines {
		if s.gone(ctx, id) {
			delete(t.Compared, id)
			continue
		}
		for _, f := range t.Compared[id] {
			if s.behind(ctx, t, f) {
				continue
			}
			answer := f.Answer
			if slices.Contains(t.Kept, kept{id, f.Kind, f.ID, true}) {
				answer = answerTake
			}
			out.Things = append(out.Things, machines.MainFinding{Machine: id, Kind: f.Kind, ID: f.ID, Title: f.Title, Fate: f.Fate, Answer: answer, At: f.At})
		}
	}
	for _, x := range s.nowhere(ctx, t) {
		at := x.Machine
		if at == "" {
			at = me.id
		}
		kind := t.kindOf(x)
		if t.Left && kind == kindPhone && (t.PhoneRan || t.Missing[kind+":"+x.ID] == answerLeave) {
			continue
		}
		answer := t.Missing[kind+":"+x.ID]
		if answer == "" && kind == kindPhone && t.PhoneRan {
			answer = answerTake
		}
		if answer == "" && kind == kindApp {
			back, err := s.isBack(ctx, x)
			if err != nil {
				return out, err
			}
			if back {
				answer = answerTake
			}
		}
		f := machines.MainFinding{Machine: at, Kind: kind, ID: x.ID, Title: x.Title, Fate: fateMissing, Answer: answer}
		if kind == kindPhone && answer == answerTake {
			f.Back = bringComes
			if t.PhoneRan {
				f.Back = bringBack
			}
		}
		if kind == kindApp && !asks && s.o.CopyOf != nil {
			if f.Copy, f.At, err = s.o.CopyOf(ctx, x.ID); err != nil {
				return out, err
			}
			if i := slices.IndexFunc(t.Bring, func(b bringing) bool { return b.ID == x.ID }); i >= 0 {
				f.Back, f.Code = t.Bring[i].State, t.Bring[i].Code
			}
			if !t.Left && answer == "" && !t.keeps(kindApp, x.ID) && (f.Back == bringAsks || f.Back == bringWaits) {
				code, err := s.waitsFor(ctx, now, x)
				if err != nil {
					return out, err
				}
				if f.Code = cmp.Or(code, f.Code); code == codeAsks {
					f.Back = bringAsks
				}
			}
		}
		out.Things = append(out.Things, f)
	}
	if !asks && s.o.Stores != nil {
		stores, err := s.o.Stores(ctx)
		if err != nil {
			return out, err
		}
		out.Stores = append(out.Stores, stores...)
	}
	return out, nil
}

// phoneRuns writes down that the phone is back, once it was seen on.
func (s *Service) phoneRuns(ctx context.Context) {
	t, asks := s.took()
	if t == nil || asks || t.PhoneRan || t.Since == 0 {
		return
	}
	d, err := s.o.Store.Q.GetDevice(ctx, s.o.Phone)
	if err != nil || d.State != string(devices.Running) || s.Held(ctx, kindPhone, s.o.Phone) {
		return
	}
	if err := s.change(func(t *taking) { t.PhoneRan = true }); err != nil {
		s.o.Log.Warn("that the phone is back is written down later", "error", err)
	}
}

// tellNoCopy tells the owner once which apps to be brought back have no copy, as soon as all backups were read.
func (s *Service) tellNoCopy(ctx context.Context) {
	t, asks := s.took()
	if t == nil || asks || t.Left || s.o.CopyOf == nil {
		return
	}
	var ids, names []string
	for _, x := range t.Apps {
		if t.Missing[kindApp+":"+x.ID] != answerTake || slices.ContainsFunc(t.Bring, func(b bringing) bool { return b.ID == x.ID }) || slices.Contains(t.Told, x.ID) {
			continue
		}
		back, err := s.isBack(ctx, x)
		if err == nil && back {
			continue
		}
		is, _, cerr := s.o.CopyOf(ctx, x.ID)
		if err = errors.Join(err, cerr); err != nil || is == "looks" || is == "waits" {
			return
		}
		if is == "none" {
			ids, names = append(ids, x.ID), append(names, textcap.Quote(cmp.Or(x.Title, x.ID), 80))
		}
	}
	if len(ids) == 0 {
		return
	}
	if err := s.change(func(t *taking) { t.Told = append(t.Told, ids...) }); err != nil {
		s.o.Log.Warn("the owner is told later which apps have no copy", "error", err)
		return
	}
	s.o.Tell(ctx, "Some apps have no copy", "All backups of the lost server were read, and none of them has a copy of "+strings.Join(names, ", ")+". It was made after the last backup, or it never came to a place outside that server. If you have backups in another place, add that place in Backups. Otherwise install the app anew.")
}

// nowhere are the things of the backup that no machine has, as far as is known. What was on the lost server is among them.
func (s *Service) nowhere(ctx context.Context, t *taking) []thing {
	return slices.DeleteFunc(t.things(), func(x thing) bool {
		kind := t.kindOf(x)
		for machine, list := range t.Compared {
			if !s.gone(ctx, machine) && slices.ContainsFunc(list, func(f finding) bool {
				return f.Kind == kind && f.ID == x.ID && (f.Fate != fateOlder || f.Answer == answerTake)
			}) {
				return true
			}
		}
		return x.Machine != "" && t.Compared[x.Machine] == nil && !s.gone(ctx, x.Machine)
	})
}

// behind says that an app left this behind when it moved to a machine that still has it. It counts once that one is given up.
func (s *Service) behind(ctx context.Context, t *taking, f finding) bool {
	x, ok := t.app(f.ID)
	return ok && f.Kind == kindApp && f.Fate == fateOlder && f.Answer == "" && x.Machine != "" &&
		!slices.ContainsFunc(s.nowhere(ctx, t), func(n thing) bool { return n.ID == x.ID && t.kindOf(n) == kindApp })
}

// isBack says that a lost app got a place after the backup, whoever brought it back.
func (s *Service) isBack(ctx context.Context, x thing) (bool, error) {
	row, err := s.o.Store.Q.ServerAppGet(ctx, x.ID)
	if err != nil {
		return false, ignoreNone(err)
	}
	return row.Placement > x.Placement, nil
}

func (s *Service) TakeOver(ctx context.Context, off, again bool) (machines.MainTaking, error) {
	if !off {
		return machines.MainTaking{}, machines.ErrWord
	}
	if t, asks := s.took(); asks && t != nil && !again && len(s.refuses(t)) > 0 {
		return machines.MainTaking{}, machines.ErrLater
	}
	if err := s.takeTerm(ctx); err != nil {
		return machines.MainTaking{}, err
	}
	return s.Taking(ctx)
}

// takeTerm makes this server the main one. The state is on the disk before the term, and the term before any order.
func (s *Service) takeTerm(ctx context.Context) error {
	if _, err := s.up(ctx); err != nil {
		return err
	}
	s.takes.Lock()
	defer s.takes.Unlock()
	t, asks := s.took()
	if !asks || t == nil {
		return machines.ErrNoWay
	}
	if s.o.Takes != nil {
		if err := s.o.Takes(ctx); err != nil {
			return err
		}
	}
	me := s.me()
	// The lost server took its term before the backup was made. The clock of this one may be behind.
	last := t.BackupAt
	s.mu.Lock()
	all := make([]*far, 0, len(s.far))
	for _, f := range s.far {
		all = append(all, f)
	}
	s.mu.Unlock()
	for _, f := range all {
		f.mu.Lock()
		if theirs := f.said.Facts.Term; me.key.Proves(theirs) {
			last = max(last, theirs.Number)
		}
		f.mu.Unlock()
	}
	now := s.o.Now()
	t = t.clone()
	t.Since, t.Left, t.Compared, t.Obeys = now.Unix(), false, map[string][]finding{}, map[string]bool{}
	if err := s.write(t); err != nil {
		return err
	}
	term := me.key.Prove(wire.NextTerm(last, now), me.id)
	b, err := json.Marshal(term)
	if err != nil {
		return err
	}
	if err := put(s.termFile(), b); err != nil {
		return err
	}
	s.taken.Store(false)
	s.mu.Lock()
	s.taking, s.self.term, s.asks = t, term, false
	s.mu.Unlock()
	// What a machine said before the owner's word is too old to decide by.
	for _, f := range all {
		f.mu.Lock()
		f.said.CheckedAt, f.said.Facts.Held = 0, nil
		f.mu.Unlock()
	}
	if err := s.noteLoss(ctx, me, t); err != nil {
		s.o.Log.Warn("that this server took over is written down later", "error", err)
	}
	s.lines.fire()
	s.Kick()
	return nil
}

// noteLoss is done again at each start until it is there.
func (s *Service) noteLoss(ctx context.Context, me self, t *taking) error {
	if t == nil || t.Since == 0 {
		return nil
	}
	if m, err := s.o.Store.Q.MachineMain(ctx); err == nil && m.Since >= t.Since || ignoreNone(err) != nil {
		return ignoreNone(err)
	}
	row, err := s.o.Store.Q.MachineGet(ctx, me.id)
	if err != nil {
		return err
	}
	b, err := json.Marshal(append([]string{}, t.Lost...))
	if err != nil {
		return err
	}
	return s.o.Store.Q.MachineMainPut(ctx, db.MachineMainPutParams{
		Way: "loss", Was: me.id, Name: row.Name, Since: t.Since, BackupAt: t.BackupAt, Addresses: string(b), TellUntil: time.Unix(t.Since, 0).Add(tellLostFor).Unix(),
	})
}

func (s *Service) GoWithout(ctx context.Context) (machines.MainTaking, error) {
	t, asks := s.took()
	if t == nil || t.Left {
		return machines.MainTaking{}, machines.ErrNoWay
	}
	if asks {
		if err := s.takeTerm(ctx); err != nil {
			return machines.MainTaking{}, err
		}
		t, _ = s.took()
	}
	left := true
	for _, id := range t.Machines {
		_, away := s.heard(id)
		if (t.Obeys[id] || !asks && !away) && !s.gone(ctx, id) {
			left = false
			continue
		}
		if err := s.takeOut(ctx, id); err != nil && !errors.Is(err, machines.ErrNotFound) {
			return machines.MainTaking{}, err
		}
		if err := s.bringHere(ctx, id); err != nil {
			return machines.MainTaking{}, err
		}
	}
	if err := s.change(func(t *taking) { t.Left = left }); err != nil {
		return machines.MainTaking{}, err
	}
	s.settled()
	return s.Taking(ctx)
}

// settled lets the parts go on that were held.
func (s *Service) settled() {
	if s.o.Settled != nil {
		s.o.Settled()
	}
	s.lines.fire()
}

// admit compares what a machine has with the backup, once, and answers whether the machine may be ordered now.
func (s *Service) admit(ctx context.Context, f *far) bool {
	t, asks := s.took()
	if asks {
		return false
	}
	if t == nil || t.Left || !slices.Contains(t.Machines, f.id) || t.Compared[f.id] != nil && t.Obeys[f.id] {
		return true
	}
	f.mu.Lock()
	held, theirs := f.said.Facts.Held, f.said.Facts.Term
	outdated := f.outdated
	f.said.CheckedAt = 0
	f.mu.Unlock()
	if outdated {
		return true
	}
	if t.Compared[f.id] != nil {
		if theirs == s.me().term {
			if err := s.change(func(t *taking) { t.Obeys[f.id] = true }); err != nil {
				s.o.Log.Warn("that a machine follows this server is not written down yet", "machine", f.id, "error", err)
			}
		}
		return true
	}
	if held == nil {
		return false
	}
	if slices.ContainsFunc(held.Phones, func(p wire.HeldPhone) bool { return p.Placement > mostPlacement }) ||
		slices.ContainsFunc(held.Apps, func(a wire.HeldApp) bool { return a.Placement > mostPlacement }) {
		s.o.Log.Warn("a machine names a placement that cannot be, so it is not taken over", "machine", f.id)
		return false
	}
	list := t.compare(f.id, *held, s.o.Phone)
	if err := s.keepKnown(ctx, f.id, list); err != nil {
		s.o.Log.Warn("what a machine has is compared later", "machine", f.id, "error", err)
		return false
	}
	named := s.notHere(ctx, origins(s.mainsOf(f.id)...))
	err := s.change(func(t *taking) {
		t.Compared[f.id], t.Named = list, origins(append(t.Named, named...)...)
		t.Named = t.Named[:min(len(t.Named), wire.MaxAddresses)]
	})
	if err != nil {
		s.o.Log.Warn("what a machine has is compared later", "machine", f.id, "error", err)
		return false
	}
	s.settled()
	return true
}

// turnOffLeft is tried until the machine did it.
func (s *Service) turnOffLeft(ctx context.Context, id string) {
	owes := func(f finding) bool { return f.Owes }
	if t, _ := s.took(); t == nil || !slices.ContainsFunc(t.Compared[id], owes) || !s.answers.TryLock() {
		return
	}
	defer s.answers.Unlock()
	t, _ := s.took()
	for i, f := range t.Compared[id] {
		if !f.Owes {
			continue
		}
		err := s.turnOff(ctx, id, f)
		if err == nil {
			err = s.change(func(t *taking) { t.Compared[id][i].Owes = false })
		}
		if err != nil {
			s.o.Log.Warn("something beside what was taken still runs", "machine", id, "kind", f.Kind, "id", f.ID, "error", err)
		}
	}
}

func (s *Service) turnOff(ctx context.Context, machine string, f finding) error {
	if f.Kind == kindPhone {
		if err := s.offAt(ctx, machine, f.Placement); !errors.Is(err, wire.ErrPlacement) {
			return err
		}
		return nil
	}
	apps, err := s.apps(ctx, machine)
	if err != nil {
		return err
	}
	if err := apps.Stop(ctx, f.ID, f.Placement); err != nil && !errors.Is(err, run.ErrNotFound) && !errors.Is(err, run.ErrPlacement) {
		return appsWord(err)
	}
	return nil
}

// keepKnown makes the rows say of what runs that it shall run. After a restore they say that nothing does, and the first
// orders would turn it off.
func (s *Service) keepKnown(ctx context.Context, machine string, list []finding) error {
	apps := false
	for _, f := range list {
		apps = apps || f.Kind == kindApp
		if f.Owes {
			name := phoneThing
			if f.Kind == kindApp {
				name = appThing + f.ID
			}
			if err := s.forgetSide(ctx, s.o.Store.Q, name, machine); err != nil {
				return err
			}
		}
		if f.Fate == fateOlder {
			if err := s.keepOlder(ctx, machine, f.ID); err != nil {
				return err
			}
		}
		if f.Fate == fateKnown && f.Kind == kindPhone {
			if err := s.phoneIsThere(ctx); err != nil {
				return err
			}
		}
		if f.Fate != fateKnown || !f.Runs {
			continue
		}
		var err error
		if f.Kind == kindPhone {
			err = s.o.Store.Q.SetDeviceState(ctx, db.SetDeviceStateParams{State: string(devices.Running), UpdatedAt: s.o.Now().Unix(), ID: f.ID})
		} else {
			_, err = s.o.Store.Q.ServerAppWantedSet(ctx, db.ServerAppWantedSetParams{Wanted: 1, ID: f.ID})
		}
		if err != nil {
			return err
		}
	}
	if apps && !s.o.AppsOn(ctx) && s.o.AppsTurnOn != nil {
		if err := s.o.AppsTurnOn(ctx); err != nil {
			return err
		}
	}
	return s.o.Store.Flush()
}

// keepOlder gives the owner time: it may be all that is left of the app.
func (s *Service) keepOlder(ctx context.Context, machine, app string) error {
	ways, err := s.o.Store.Q.WaysBackOf(ctx, appThing+app)
	for _, w := range ways {
		if w.Machine == machine && err == nil {
			_, err = s.o.Store.Q.WayBackKeep(ctx, db.WayBackKeepParams{DeleteAt: s.o.Now().Add(tellLostFor).Unix(), Job: w.Job})
		}
	}
	return err
}

func (s *Service) AnswerFinding(ctx context.Context, machine, kind, id string, take bool) (machines.MainTaking, error) {
	s.answers.Lock()
	defer s.answers.Unlock()
	if err := s.dropAnswer(kind, id); err != nil {
		return machines.MainTaking{}, err
	}
	out, err := s.answer(ctx, machine, kind, id, take)
	if errors.Is(err, ErrSettles) {
		return s.takingAfter(ctx, s.keepAnswer(kept{machine, kind, id, take}))
	}
	return out, err
}

func (s *Service) answer(ctx context.Context, machine, kind, id string, take bool) (machines.MainTaking, error) {
	t, asks := s.took()
	if t == nil || asks || t.Left && kind != kindApp && t.Compared[machine] != nil {
		return machines.MainTaking{}, machines.ErrTaking
	}
	answer := answerLeave
	if take {
		answer = answerTake
	}
	i := slices.IndexFunc(t.Compared[machine], func(f finding) bool { return f.Kind == kind && f.ID == id })
	gone := s.gone(ctx, machine)
	if x, ok := t.app(id); gone && i >= 0 && kind == kindApp && ok && x.Machine != machine {
		// What was chosen went with its machine. That is no word for the copy.
		return machines.MainTaking{}, machines.ErrNotFound
	}
	if i < 0 || gone {
		return s.answerMissing(ctx, t, kind, id, answer)
	}
	f := t.Compared[machine][i]
	if s.behind(ctx, t, f) {
		return machines.MainTaking{}, machines.ErrNotFound
	}
	if f.Answer == answer {
		return s.Taking(ctx)
	}
	if f.Fate == fateKnown || f.Answer == answerTake {
		return machines.MainTaking{}, machines.ErrNoWay
	}
	var err error
	if kind == kindPhone {
		err = s.answerPhone(ctx, t, machine, f, take)
	} else {
		err = s.answerApp(ctx, t, machine, f, take)
	}
	if err != nil {
		return machines.MainTaking{}, err
	}
	err = s.change(func(t *taking) {
		// The one that is taken is the only one from now on.
		for m, list := range t.Compared {
			for i := range list {
				if x := &list[i]; take && m != machine && x.Kind == kind && x.ID == id {
					x.leave()
				}
			}
		}
		x := &t.Compared[machine][i]
		x.Answer, x.Owes = answer, false
		if take && kind == kindApp {
			s.unbring(t, id)
		}
	})
	if err != nil {
		return machines.MainTaking{}, err
	}
	s.settled()
	return s.Taking(ctx)
}

func (s *Service) answerMissing(ctx context.Context, t *taking, kind, id, answer string) (machines.MainTaking, error) {
	if !slices.ContainsFunc(s.nowhere(ctx, t), func(x thing) bool { return x.ID == id && t.kindOf(x) == kind }) {
		return machines.MainTaking{}, machines.ErrNotFound
	}
	if i := slices.IndexFunc(t.Apps, func(x thing) bool { return x.ID == id }); i >= 0 && kind == kindApp {
		back, err := s.isBack(ctx, t.Apps[i])
		switch {
		case err != nil:
			return machines.MainTaking{}, err
		case back && answer == answerLeave:
			return machines.MainTaking{}, machines.ErrNoWay
		case back:
			err = s.change(func(t *taking) { t.Missing[kind+":"+id] = answer })
			return s.takingAfter(ctx, err)
		}
	}
	was := t.Missing[kind+":"+id]
	err := s.change(func(t *taking) {
		t.Missing[kind+":"+id] = answer
		t.Bring = slices.DeleteFunc(t.Bring, func(b bringing) bool { return b.ID == id && kind == kindApp && !b.Ordered })
	})
	if err != nil {
		return machines.MainTaking{}, err
	}
	if s.o.Missing != nil {
		err := s.o.Missing(ctx, kind, id, answer == answerTake)
		if errors.Is(err, ErrSettles) {
			return machines.MainTaking{}, err
		}
		if err != nil {
			return machines.MainTaking{}, errors.Join(err, s.change(func(t *taking) { t.Missing[kind+":"+id] = was }))
		}
	}
	s.settled()
	return s.Taking(ctx)
}

func (s *Service) takingAfter(ctx context.Context, err error) (machines.MainTaking, error) {
	if err != nil {
		return machines.MainTaking{}, err
	}
	return s.Taking(ctx)
}

// FoundApp asks the machine itself, since the backup knows nothing of the app or an older plan.
func (s *Service) FoundApp(ctx context.Context, machine, id string) (machines.MainFoundApp, error) {
	t, err := s.Taking(ctx)
	if err != nil {
		return machines.MainFoundApp{}, err
	}
	if !slices.ContainsFunc(t.Things, func(f machines.MainFinding) bool {
		return f.Machine == machine && f.Kind == kindApp && f.ID == id && f.Fate != fateMissing
	}) {
		return machines.MainFoundApp{}, machines.ErrNotFound
	}
	apps, err := s.apps(ctx, machine)
	if err != nil {
		return machines.MainFoundApp{}, err
	}
	p, err := apps.Plan(ctx, id)
	if err != nil {
		return machines.MainFoundApp{}, appsWord(err)
	}
	if p.App != id || spec.Check(p) != nil {
		return machines.MainFoundApp{}, machines.ErrState
	}
	out := machines.MainFoundApp{Title: p.Title, Images: []string{}, Wishes: p.Wishes()}
	for _, x := range p.Services {
		i := x.Image
		i.Digest = ""
		if name := i.String(); !slices.Contains(out.Images, name) {
			out.Images = append(out.Images, name)
		}
	}
	return out, nil
}

// afterTaking does once in each run of this server what the word of the owner allows beside the machines.
func (s *Service) afterTaking() {
	t, asks := s.took()
	if s.o.Taken == nil || t == nil || asks || t.Since == 0 || len(t.Machines) == 0 || s.taken.Swap(true) {
		return
	}
	s.works.Go(func() { s.o.Taken(s.ctx) })
}

// sayNewer is done when the lost server proves that it heard. Anybody could answer at an old address.
func sayNewer(ctx context.Context, client *http.Client, key wire.PrivateKey, to string, n wire.Newer) error {
	b, err := json.Marshal(n)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, to+wire.NewerPath, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	var h wire.HeardNewer
	if res.StatusCode != http.StatusOK || wire.Decode(res.Body, maxNewer, &h) != nil || !key.WasHeard(n, h) {
		return wire.ErrMessage
	}
	return nil
}

// found says that something lies on a machine that the backup had as leaving. It stays, then.
func (s *Service) found(id string) bool {
	t, _ := s.took()
	return t != nil && len(t.Compared[id]) > 0
}

// mayLeave says that nothing on a machine still waits for the owner's answer.
func (s *Service) mayLeave(id string) error {
	t, asks := s.took()
	if t == nil || t.Left && !asks || !slices.Contains(t.Machines, id) {
		return nil
	}
	if asks || t.Compared[id] == nil {
		return machines.ErrTaking
	}
	if slices.ContainsFunc(t.Compared[id], finding.open) {
		return machines.ErrUsed
	}
	return nil
}

// undecided says that a phone on the machine may be the one, so that nobody turns it off as an old one.
func (s *Service) undecided(id string) bool {
	t, asks := s.took()
	if t == nil || t.Left || !slices.Contains(t.Machines, id) {
		return asks
	}
	return asks || t.Compared[id] == nil || slices.ContainsFunc(t.Compared[id], func(f finding) bool { return f.Kind == kindPhone && f.open() })
}

// leftAt are the things the owner left on a machine. They go with it.
func (s *Service) leftAt(id string) []machines.Use {
	out := []machines.Use{}
	if t, _ := s.took(); t != nil {
		for _, f := range t.Compared[id] {
			if f.Kind == kindApp && f.Answer == answerLeave && f.Fate != fateNewer {
				out = append(out, machines.Use{Kind: machines.UseKept, ID: f.ID})
			}
		}
	}
	return out
}

// highest is above every number a machine has for this thing, so that the next one is new everywhere.
func (t *taking) highest(kind, id string) int64 {
	n := int64(0)
	for _, list := range t.Compared {
		for _, f := range list {
			if f.Kind == kind && f.ID == id {
				n = max(n, f.Placement)
			}
		}
	}
	return n
}

// forgetSide keeps an older phone or app from being deleted by itself: the owner has just decided about it.
func (s *Service) forgetSide(ctx context.Context, q *db.Queries, name, machine string) error {
	ways, err := q.WaysBackOf(ctx, name)
	for _, w := range ways {
		if w.Machine == machine && err == nil {
			_, err = q.WayBackDelete(ctx, w.Job)
		}
	}
	return err
}

// mustLeave says that what the rows have on a machine is turned off before the same thing is taken on another one. A
// machine that did not come yet turns it off when it does.
func (s *Service) mustLeave(ctx context.Context, t *taking, from, to string) bool {
	return from != to && (from == "" || !s.gone(ctx, from) && (t.Compared[from] != nil || !slices.Contains(t.Machines, from)))
}

func (s *Service) answerPhone(ctx context.Context, t *taking, machine string, f finding, take bool) error {
	// On its own machine the old one is gone, so what is there is the phone, on or off.
	here := take || f.Fate == fateNewer
	if here && f.Is == "" {
		return machines.ErrNotBuilt
	}
	if !take {
		if err := s.offAt(ctx, machine, f.Placement); err != nil {
			return err
		}
	}
	if was := s.where(); take && s.mustLeave(ctx, t, was.Machine, machine) {
		if err := s.offAt(ctx, was.Machine, was.Placement); err != nil && !errors.Is(err, wire.ErrPlacement) {
			return err
		}
	}
	if here {
		if err := s.phoneIsThere(ctx); err != nil {
			return err
		}
	}
	err := s.o.Store.Tx(ctx, func(q *db.Queries) error {
		if err := s.forgetSide(ctx, q, phoneThing, machine); err != nil {
			return err
		}
		d, err := q.GetDevice(ctx, s.o.Phone)
		if err != nil {
			return err
		}
		at := db.PhoneKeepParams{Machine: d.Machine, Placement: d.Placement, Last: t.highest(kindPhone, f.ID), ID: s.o.Phone}
		if !here {
			return q.PhoneKeep(ctx, at)
		}
		at.Machine, at.Placement = machine, f.Placement
		state := devices.Stopped
		if take && f.Runs {
			state = devices.Running
		}
		return errors.Join(q.PhoneKeep(ctx, at),
			q.SetDeviceData(ctx, db.SetDeviceDataParams{DataID: f.Is, ID: s.o.Phone}),
			q.SetDeviceState(ctx, db.SetDeviceStateParams{State: string(state), UpdatedAt: s.o.Now().Unix(), ID: s.o.Phone}))
	})
	if err == nil {
		err = s.o.Store.Flush()
	}
	if err != nil {
		return err
	}
	return s.readPlace(ctx)
}

// phoneIsThere ends the wait for the phone of the backup, which would be put over the one that lives.
func (s *Service) phoneIsThere(ctx context.Context) error {
	if s.o.Missing == nil {
		return nil
	}
	return s.o.Missing(ctx, kindPhone, s.o.Phone, false)
}

func (s *Service) offAt(ctx context.Context, machine string, placement int64) error {
	p, free, err := s.PhoneAt(ctx, machine, placement)
	if err != nil {
		return err
	}
	defer func() { _ = free() }()
	if err := p.Stop(ctx, s.o.Phone); err != nil && !errors.Is(err, devices.ErrNotFound) {
		return err
	}
	return nil
}

func (s *Service) answerApp(ctx context.Context, t *taking, machine string, f finding, take bool) error {
	a := Adoption{Machine: machine, App: f.ID, Placement: f.Placement, Runs: take && f.Runs}
	if take || f.Fate == fateNewer {
		if s.o.Adopt == nil {
			return machines.ErrNotBuilt
		}
		if take {
			apps, err := s.apps(ctx, machine)
			if err != nil {
				return err
			}
			p, err := apps.Plan(ctx, f.ID)
			if err != nil {
				return appsWord(err)
			}
			if hash, err := spec.Hash(p); err != nil || hash != f.Is {
				return machines.ErrState
			}
			a.Plan = &p
			row, err := s.o.Store.Q.ServerAppGet(ctx, f.ID)
			if ignoreNone(err) != nil {
				return err
			}
			a.Off = err == nil && s.mustLeave(ctx, t, row.Machine, machine)
		}
		if err := s.o.Adopt(ctx, a); err != nil {
			return err
		}
	}
	if !take {
		if err := s.turnOff(ctx, machine, f); err != nil {
			return err
		}
	}
	err := s.o.Store.Tx(ctx, func(q *db.Queries) error {
		return errors.Join(s.forgetSide(ctx, q, appThing+f.ID, machine),
			q.ServerAppPlacementRaise(ctx, db.ServerAppPlacementRaiseParams{App: f.ID, Placement: t.highest(kindApp, f.ID)}))
	})
	return errors.Join(err, s.o.Store.Flush())
}

func appsWord(err error) error {
	switch {
	case errors.Is(err, run.ErrUnavailable):
		return wire.ErrAway
	case errors.Is(err, errors.ErrUnsupported):
		return wire.ErrProtocol
	case errors.Is(err, run.ErrNotFound), errors.Is(err, run.ErrState), errors.Is(err, run.ErrPlacement):
		return machines.ErrState
	}
	return err
}

// askAgain is for a server whose term was too low: a machine that never obeyed it follows another main server. The
// owner has to say again that this one is off.
func (s *Service) askAgain(id string) bool {
	s.takes.Lock()
	defer s.takes.Unlock()
	t, asks := s.took()
	if t == nil || asks || t.Left || !slices.Contains(t.Machines, id) || t.Obeys[id] {
		return false
	}
	if err := os.Remove(s.termFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.o.Log.Warn("the term of this server stays", "error", err)
		return false
	}
	s.mu.Lock()
	s.asks, s.self.term = true, wire.Term{}
	s.mu.Unlock()
	return true
}

// giveUp ends what this server does as the main one. The role is on the disk first, so that it stays so after a power cut.
func (s *Service) giveUp(t wire.Term, panel string) error {
	s.places.Lock()
	defer s.places.Unlock()
	if s.newer.Load() {
		return nil
	}
	if err := role.Change(s.o.Dir, role.Role{State: role.Replaced, Term: t, To: t.Machine(), Panel: panel}, false, s.o.Now()); err != nil {
		return err
	}
	s.newer.Store(true)
	s.o.Log.Warn("another server is the main one of this Popcan now", "machine", t.Machine())
	s.works.Go(func() {
		s.o.Tell(s.ctx, "Another server took over", "Your servers follow another copy of this Popcan now. This one turns off its phone and its apps and takes no part any more. Its data stays.")
		if s.o.Replaced != nil {
			s.o.Replaced(s.ctx)
		}
	})
	return nil
}

// ServeNewer is at wire.NewerPath. It hears a wire.Newer.
func (s *Service) ServeNewer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var n wire.Newer
	if r.Method != http.MethodPost || !s.o.On(ctx) || s.asking() || wire.Decode(r.Body, maxNewer, &n) != nil {
		http.NotFound(w, r)
		return
	}
	me, err := s.loaded(ctx)
	if err != nil || me.term == (wire.Term{}) || !me.key.ProvesNewer(n, me.term.Number) {
		http.NotFound(w, r)
		return
	}
	if err := s.giveUp(n.Term, n.Panel); err != nil {
		s.o.Log.Error("this server heard of a newer one and could not write it down", "error", err)
		http.Error(w, "", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(me.key.HearNewer(n))
}

// loaded is this machine with its key also before the tunnel is open.
func (s *Service) loaded(ctx context.Context) (self, error) {
	if me := s.me(); !me.key.IsZero() {
		return me, nil
	}
	s.raise.Lock()
	defer s.raise.Unlock()
	return s.load(ctx)
}

// tellOther looks for the server this one took the role back from, which begins as the main one when it comes to life. One
// that is here as a helper needs no word: nobody orders it to begin any more.
func (s *Service) tellOther(ctx context.Context) {
	now := s.o.Now()
	if s.o.HTTP == nil || now.Sub(s.otherTold) < tellLostEvery || s.asking() || s.newer.Load() {
		return
	}
	s.otherTold = now
	x, ok := handover.TellOther(s.o.Dir, now)
	if !ok {
		return
	}
	heard := func() {
		if err := handover.ToldOther(s.o.Dir); err != nil {
			s.o.Log.Warn("the other server is told again", "error", err)
		}
	}
	if _, away := s.heard(x.Machine); !away {
		heard()
		return
	}
	me, own := s.me(), strings.TrimRight(s.addresses(ctx).Panel, "/")
	n := me.key.SayNewer(me.term, own)
	// Two of the addresses may lead to it.
	told := sync.OnceFunc(func() {
		heard()
		s.o.Tell(ctx, "The other server came back", "It heard that this server is the main one again, and turned itself off.")
	})
	for _, to := range x.Panels {
		if to == own {
			continue
		}
		s.works.Go(func() {
			ctx, stop := context.WithTimeout(ctx, tellLostWait)
			defer stop()
			if err := sayNewer(ctx, s.o.HTTP, me.key, to, n); err != nil {
				s.o.Log.Debug("the other server was not told", "error", err)
				return
			}
			told()
		})
	}
}
