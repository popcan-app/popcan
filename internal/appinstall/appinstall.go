package appinstall

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/apphistory"
	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	Install = "install"
	Update  = "update"
	File    = "file"

	Queued      = "queued"
	Waiting     = "waiting"
	Downloading = "downloading"
	Installing  = "installing"
	Done        = "done"
	Failed      = "failed"
	Cancelled   = "cancelled"

	PhoneOff = "phone-off"
	Agent    = "agent"
	Owner    = "owner"
	Night    = "night"
	Backup   = "backup"

	MaxActive = 200
	keepJobs  = 200
	lastJobs  = 50

	tick        = 15 * time.Second
	installWait = 5 * time.Minute
	maxTries    = 20
	sourceWait  = time.Hour
	autoRetry   = 24 * time.Hour

	// NewADay is how many new apps agents and clients may bring in a day, all together.
	NewADay   = 10
	aDay      = 24 * time.Hour
	backupFor = 30 * time.Minute
)

var (
	ErrInvalid  = errors.New("appinstall: invalid request")
	ErrNotFound = errors.New("appinstall: not found")
	ErrActive   = errors.New("appinstall: this app is being installed already")
	ErrLimit    = errors.New("appinstall: too many installs are waiting")
	ErrDaily    = errors.New("appinstall: agents and clients brought enough new apps today")
	ErrBusy     = errors.New("appinstall: another file is being read")
	ErrPhoneOff = errors.New("appinstall: the phone is off")
	ErrChecksum = errors.New("appinstall: the phone received other bytes")
	// ErrLater is what BeforeUpdate answers while another backup or a restore goes on.
	ErrLater   = errors.New("appinstall: a backup or a restore goes on")
	ErrVerdict = errors.New("appinstall: this file cannot be installed")
)

type Phone interface {
	Running() bool
	Do(ctx context.Context, f func(*deviceapi.Client) error) error
	Upload(ctx context.Context, h deviceapi.UploadHeader, body io.Reader) (deviceapi.UploadResult, error)
	Subscribe(ctx context.Context) (<-chan deviceapi.Event, func(), error)
}

type Updates interface {
	Find(pkg string) (appupdates.Update, bool)
	Open(ctx context.Context, pkg string) (appupdates.Update, io.ReadCloser, error)
	Updates() []appupdates.Update
	Done(pkg string)
}

type Options struct {
	Phone   Phone
	Queries *db.Queries
	Updates Updates
	// Source finds a catalogue, which installs when it is a Downloader or an Installer.
	Source func(ctx context.Context, id string) (catalogue.Source, bool)
	Now    func() time.Time
	Log    *slog.Logger
	Arch   string
	// Busy says who uses the app now: Agent, Owner or nobody.
	Busy func(ctx context.Context, pkg string) string
	// Auto says whether updates install by themselves, Quiet whether now is the time for it.
	Auto  func(ctx context.Context) bool
	Quiet func(ctx context.Context) bool
	// Held says that no job may start now, because the phone is about to restart.
	Held func() bool
	// BeforeUpdate makes a backup, which stops the phone, so Backs says whether one is made and Anyone who would lose
	// their work to it.
	BeforeUpdate func(ctx context.Context, what string) error
	Backs        func(ctx context.Context) bool
	Anyone       func() string
	Permit       func(ctx context.Context, pkg, group, level string) error
	Audit        func(ctx context.Context, actor, action, target string, status int)
	History      func(ctx context.Context, app, action string, who apphistory.Who, code string)
	// Brought hears of a new app that somebody else than the owner brought.
	Brought func(ctx context.Context, j AppJob)
	// Arrived hears of every app this package installed, with the name its source gives it.
	Arrived func(ctx context.Context, pkg, name string)
	// Look is how often Busy is asked while the store of the phone downloads.
	Look    time.Duration
	Changed func()
}

type Service struct {
	o       Options
	wake    chan struct{}
	inspect chan struct{}
	started time.Time

	mu      sync.Mutex
	files   map[string]AppFile
	current string
	stop    context.CancelCauseFunc
	tries   map[string]int
	backed  time.Time
	holding string
	// received counts the bytes of the download of the current job.
	received atomic.Int64
}

func New(o Options) *Service {
	if o.Look <= 0 {
		o.Look = 5 * time.Second
	}
	return &Service{o: o, tries: map[string]int{}, wake: make(chan struct{}, 1), inspect: make(chan struct{}, 1), files: map[string]AppFile{}, started: o.Now()}
}

// By is who asked: the owner, a token's client, or Popcan itself for an automatic update.
type By struct {
	Kind  string
	Actor string
	Label string
}

type AppJob struct {
	ID          string `json:"id"`
	App         string `json:"app"`
	Kind        string `json:"kind" enum:"install,update,file"`
	Source      string `json:"source,omitempty"`
	Name        string `json:"name,omitempty"`
	VersionCode int64  `json:"versionCode,omitempty"`
	VersionName string `json:"versionName,omitempty"`
	Size        int64  `json:"size,omitempty"`
	Received    int64  `json:"received,omitempty" doc:"Bytes of size that came so far, only while downloading"`
	Status      string `json:"status" enum:"queued,waiting,downloading,installing,done,failed,cancelled"`
	Reason      string `json:"reason,omitempty" doc:"Why it waits (phone-off, agent, owner, source, backup) or failed, as a code"`
	Users       []int  `json:"users,omitempty" doc:"The Android profiles that get it, 0 for the main one; missing for those that have it"`
	Auto        bool   `json:"auto" doc:"Popcan started it by itself"`
	By          string `json:"by" enum:"owner,agent,skill,client,popcan"`
	Label       string `json:"label,omitempty"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
	FinishedAt  int64  `json:"finishedAt,omitempty"`
}

func usersOf(r db.AppJob) []int {
	var out []int
	_ = json.Unmarshal([]byte(r.Users), &out)
	return out
}

func view(r db.AppJob) AppJob {
	return AppJob{
		Users: usersOf(r), ID: r.ID, App: r.App, Kind: r.Kind, Source: r.Source, Name: r.Name, VersionCode: r.VersionCode, VersionName: r.VersionName, Size: r.Size, Status: r.Status, Reason: r.Reason,
		Auto: r.Auto != 0, By: r.KindBy, Label: r.Label, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, FinishedAt: r.FinishedAt,
	}
}

func (s *Service) changed() {
	if s.o.Changed != nil {
		s.o.Changed()
	}
}

func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// How is what was chosen for a new app.
type How struct {
	// Permissions are a level per group, for the main phone only.
	Permissions map[string]string
	// Users are the Android profiles that get it. None means the main phone, or who has the app already.
	Users []int
	// Held leaves a new app without the permissions Popcan gives by itself, until the owner installs it.
	Held bool
	// New says that the phone does not have the app. Held ones are counted.
	New bool
}

func flag(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func (s *Service) add(ctx context.Context, r db.AppJobAddParams, by By, how How) (AppJob, error) {
	perms, users := how.Permissions, how.Users
	if !deviceapi.ValidPackage(r.App) || len(users) > deviceapi.MaxStoreUsers || slices.ContainsFunc(users, func(u int) bool { return !deviceapi.ValidProfileUser(u) }) || len(perms) > len(deviceapi.PermissionGroups) {
		return AppJob{}, ErrInvalid
	}
	for g, l := range perms {
		if !slices.Contains(deviceapi.PermissionGroups, g) || !slices.Contains(deviceapi.PermissionLevels, l) {
			return AppJob{}, ErrInvalid
		}
	}
	if perms == nil || how.Held {
		perms = map[string]string{}
	}
	p, err := json.Marshal(perms)
	if err != nil {
		return AppJob{}, err
	}
	if users == nil {
		users = []int{}
	}
	u, err := json.Marshal(users)
	if err != nil {
		return AppJob{}, err
	}
	now := s.o.Now().Unix()
	r.ID, r.CreatedAt, r.UpdatedAt, r.Permissions, r.Users, r.Held = ids.New("job_"), now, now, string(p), string(u), flag(how.Held)
	r.KindBy, r.Actor, r.Label, r.Name = by.Kind, by.Actor, textcap.Line(by.Label, 80), textcap.Line(r.Name, 100)
	r.VersionName, r.Signers = textcap.Line(r.VersionName, 64), cmp.Or(r.Signers, "[]")
	s.mu.Lock()
	defer s.mu.Unlock()
	n, err := s.o.Queries.AppJobCount(ctx)
	if err != nil {
		return AppJob{}, err
	}
	if n >= MaxActive {
		return AppJob{}, ErrLimit
	}
	if how.Held && how.New {
		n, err := s.o.Queries.AppJobsAskedSince(ctx, s.o.Now().Add(-aDay).Unix())
		if err != nil {
			return AppJob{}, err
		}
		if n >= NewADay {
			return AppJob{}, ErrDaily
		}
	}
	n, err = s.o.Queries.AppJobAdd(ctx, r)
	if err != nil {
		return AppJob{}, err
	}
	if n == 0 {
		return AppJob{}, ErrActive
	}
	row, err := s.o.Queries.AppJobGet(ctx, r.ID)
	s.Wake()
	s.changed()
	return view(row), err
}

func (s *Service) Update(ctx context.Context, pkg string, by By) (AppJob, error) {
	return s.update(ctx, pkg, by, false)
}

func (s *Service) update(ctx context.Context, pkg string, by By, auto bool) (AppJob, error) {
	u, ok := s.o.Updates.Find(pkg)
	if !ok {
		return AppJob{}, ErrNotFound
	}
	r := db.AppJobAddParams{App: pkg, Kind: Update, Source: u.Source, VersionCode: u.Version.VersionCode, VersionName: u.Version.VersionName, Sha256: u.Version.SHA256, Size: u.Version.Size}
	signers, err := json.Marshal(append([]string{}, u.Version.Signers...))
	if err != nil {
		return AppJob{}, err
	}
	r.Auto, r.Signers = flag(auto), string(signers)
	return s.add(ctx, r, by, How{})
}

// UpdateAll starts every update that is not under way. It answers the new jobs.
func (s *Service) UpdateAll(ctx context.Context, by By) ([]AppJob, error) {
	out := []AppJob{}
	for _, u := range s.o.Updates.Updates() {
		j, err := s.Update(ctx, u.Package, by)
		if errors.Is(err, ErrActive) || errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return out, err
		}
		out = append(out, j)
	}
	return out, nil
}

// Install brings an app of a catalogue. versionCode 0 is the suggested version.
func (s *Service) Install(ctx context.Context, source, ref, pkg, name string, v catalogue.Version, by By, how How) (AppJob, error) {
	src, ok := s.o.Source(ctx, source)
	if !ok || ref == "" || len(ref) > catalogue.MaxID {
		return AppJob{}, ErrInvalid
	}
	_, down := src.(catalogue.Downloader)
	_, inst := src.(catalogue.Installer)
	if !down && !inst || down && slices.ContainsFunc(how.Users, func(u int) bool { return u != 0 }) {
		return AppJob{}, ErrInvalid
	}
	signers := "[]"
	if inst {
		if len(how.Users) == 0 {
			how.Users = []int{0}
		}
		b, err := json.Marshal(append([]string{}, v.Signers...))
		if err != nil {
			return AppJob{}, err
		}
		signers = string(b)
	}
	return s.add(ctx, db.AppJobAddParams{App: pkg, Kind: Install, Source: source, Ref: ref, Name: name, VersionCode: v.Code, VersionName: v.Name, Size: v.Size, Signers: signers}, by, how)
}

// InstallFile installs the bytes Inspect read, by the file's id.
func (s *Service) InstallFile(ctx context.Context, id string, by By, perms map[string]string) (AppJob, error) {
	f, err := s.File(id)
	if err != nil {
		return AppJob{}, err
	}
	if !f.Installable {
		return AppJob{}, ErrVerdict
	}
	signers, err := json.Marshal(f.Signers)
	if err != nil {
		return AppJob{}, err
	}
	j, err := s.add(ctx, db.AppJobAddParams{
		App: f.Package, Kind: File, Name: cmp.Or(f.Label, f.Name), Upload: f.upload, VersionCode: f.VersionCode, VersionName: f.VersionName, Sha256: f.SHA256, Size: f.Size, Signers: string(signers),
	}, by, How{Permissions: perms, Held: by.Kind != apphistory.KindOwner, New: f.Installed == nil})
	if err != nil {
		return AppJob{}, err
	}
	s.mu.Lock()
	delete(s.files, id)
	s.mu.Unlock()
	return j, nil
}

func (s *Service) Jobs(ctx context.Context) (active, last []AppJob, err error) {
	a, err := s.o.Queries.AppJobActive(ctx)
	if err != nil {
		return nil, nil, err
	}
	l, err := s.o.Queries.AppJobLast(ctx, lastJobs)
	if err != nil {
		return nil, nil, err
	}
	active, last = make([]AppJob, 0, len(a)), make([]AppJob, 0, len(l))
	s.mu.Lock()
	current := s.current
	s.mu.Unlock()
	for _, r := range a {
		j := view(r)
		if r.ID == current && r.Status == Downloading {
			j.Received = min(s.received.Load(), r.Size)
		}
		active = append(active, j)
	}
	for _, r := range l {
		last = append(last, view(r))
	}
	return active, last, nil
}

// Cancel stops a job that has not reached the phone's installer.
func (s *Service) Cancel(ctx context.Context, id string) error {
	if !ids.Valid(id, "job_") {
		return ErrNotFound
	}
	row, err := s.o.Queries.AppJobGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	n, err := s.o.Queries.AppJobCancel(ctx, db.AppJobCancelParams{Now: s.o.Now().Unix(), ID: id})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrActive
	}
	s.mu.Lock()
	if s.current == id && s.stop != nil {
		s.stop(catalogue.ErrStop)
	}
	s.mu.Unlock()
	if row.Upload != "" && s.o.Phone.Running() {
		s.discard(ctx, row.Upload)
	}
	_ = s.o.Queries.AppJobPrune(ctx, keepJobs)
	s.changed()
	return nil
}

func (s *Service) Run(ctx context.Context) {
	if err := s.o.Queries.AppJobResume(ctx); err != nil {
		s.o.Log.Warn("resuming app installs", "err", err)
	}
	t := time.NewTicker(tick)
	defer t.Stop()
	for ctx.Err() == nil {
		s.Pass(ctx)
		select {
		case <-ctx.Done():
		case <-t.C:
		case <-s.wake:
		}
	}
}

// Pass goes once through everything that waits, one after another.
func (s *Service) Pass(ctx context.Context) {
	if s.o.Phone.Running() {
		s.expire(ctx, maxFiles)
	}
	s.plan(ctx)
	rows, err := s.o.Queries.AppJobActive(ctx)
	if err != nil {
		return
	}
	for _, r := range rows {
		if ctx.Err() != nil {
			return
		}
		s.one(ctx, r)
	}
}

// plan starts updates by itself when the owner chose that. A version that failed is left alone for a day.
func (s *Service) plan(ctx context.Context) {
	if s.paused() || !s.o.Phone.Running() || !s.o.Auto(ctx) || !s.o.Quiet(ctx) {
		return
	}
	for _, u := range s.o.Updates.Updates() {
		if s.away(ctx, u.Source) {
			continue
		}
		n, err := s.o.Queries.AppJobFailedSince(ctx, db.AppJobFailedSinceParams{App: u.Package, VersionCode: u.Version.VersionCode, FinishedAt: s.o.Now().Add(-autoRetry).Unix()})
		if err != nil || n > 0 {
			continue
		}
		_, _ = s.update(ctx, u.Package, By{Kind: apphistory.KindPopcan, Actor: apphistory.KindPopcan}, true)
	}
}

// away says that the phone's own store cannot install now, so trying would only fail every night.
func (s *Service) away(ctx context.Context, source string) bool {
	src, ok := s.o.Source(ctx, source)
	if _, installs := src.(catalogue.Installer); !ok || !installs {
		return false
	}
	return !src.Info(ctx).Available
}

type waits string

func (w waits) Error() string { return "appinstall: waits: " + string(w) }

type fails string

func (f fails) Error() string { return "appinstall: failed: " + string(f) }

// partly is an install that failed after the app came to the phone.
type partly struct{ fails }

func (p partly) Unwrap() error { return p.fails }

var (
	errGone    = errors.New("appinstall: the job ended")
	errAlready = errors.New("appinstall: this version is installed")
)

// Plan starts the automatic updates that are due now, before the next pass would.
func (s *Service) Plan(ctx context.Context) { s.plan(ctx) }

func (s *Service) paused() bool { return s.o.Held != nil && s.o.Held() }

func (s *Service) one(ctx context.Context, r db.AppJob) {
	run, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	s.mu.Lock()
	if s.paused() {
		s.mu.Unlock()
		return
	}
	s.current, s.stop = r.ID, cancel
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.current, s.stop = "", nil
		s.mu.Unlock()
	}()
	fresh, err := s.install(run, ctx, &r)
	if ctx.Err() != nil || errors.Is(err, errGone) {
		return
	}
	if w, ok := errors.AsType[waits](err); ok {
		if r.Status != Waiting || r.Reason != string(w) {
			_ = s.state(ctx, &r, Waiting, string(w))
		}
		return
	}
	s.mu.Lock()
	delete(s.tries, r.ID)
	s.mu.Unlock()
	s.finish(ctx, r, fresh, err)
}

func (s *Service) state(ctx context.Context, r *db.AppJob, status, reason string) error {
	n, err := s.o.Queries.AppJobState(ctx, db.AppJobStateParams{Status: status, Reason: reason, Now: s.o.Now().Unix(), ID: r.ID})
	if err != nil {
		return err
	}
	if n == 0 {
		return errGone
	}
	r.Status, r.Reason = status, reason
	s.changed()
	return nil
}

const (
	begunNew  = "new"
	begunOver = "over"
)

// begin remembers that the phone got the app from here on, for a server that is restarted before the phone answers.
func (s *Service) begin(ctx context.Context, r *db.AppJob, fresh bool, status string) error {
	begun := begunOver
	if fresh {
		begun = begunNew
	}
	n, err := s.o.Queries.AppJobBegin(ctx, db.AppJobBeginParams{Status: status, Begun: begun, Now: s.o.Now().Unix(), ID: r.ID})
	if err != nil {
		return err
	}
	if n == 0 {
		return errGone
	}
	r.Status, r.Reason, r.Begun = status, "", begun
	s.changed()
	return nil
}

func (s *Service) finish(ctx context.Context, r db.AppJob, fresh bool, err error) {
	status, reason, code, action := Done, "", 200, "app-installed"
	already := errors.Is(err, errAlready)
	_, there := errors.AsType[partly](err)
	if already {
		reason, err = "already", nil
	}
	if !fresh {
		action = "app-updated"
	}
	if err != nil {
		status, reason, code, action = Failed, "internal", 502, "app-install-failed"
		var f fails
		switch {
		case errors.As(err, &f):
			reason = string(f)
		case deviceapi.Code(err) != "":
			reason = word(deviceapi.Code(err))
		default:
			s.o.Log.Warn("installing an app", "app", r.App, "err", err)
		}
		if reason == Night {
			status = Cancelled
		}
		if r.Upload != "" {
			s.discard(ctx, r.Upload)
		}
	}
	n, dbErr := s.o.Queries.AppJobFinish(ctx, db.AppJobFinishParams{Status: status, Reason: reason, Now: s.o.Now().Unix(), ID: r.ID})
	if dbErr != nil {
		s.o.Log.Warn("ending an app install", "err", dbErr)
		return
	}
	if err == nil && n == 0 && !already {
		// The phone was past the point where the store could stop it.
		n, _ = s.o.Queries.AppJobLanded(ctx, db.AppJobLandedParams{Now: s.o.Now().Unix(), ID: r.ID})
	}
	if err == nil && n > 0 {
		s.o.Updates.Done(r.App)
	}
	if err == nil || there {
		if n > 0 && s.o.Arrived != nil {
			s.o.Arrived(ctx, r.App, r.Name)
		}
	}
	if n == 0 || status == Cancelled || already {
		s.changed()
		return
	}
	if s.o.Audit != nil {
		s.o.Audit(ctx, r.Actor, action, r.App, code)
	}
	if s.o.History != nil {
		what, detail := apphistory.Installed, r.VersionName
		switch {
		case err != nil:
			what, detail = apphistory.Failed, reason
		case !fresh:
			what = apphistory.Updated
		}
		s.o.History(ctx, r.App, what, apphistory.Who{Kind: r.KindBy, Actor: r.Actor, Label: r.Label}, detail)
	}
	if s.o.Brought != nil && (err == nil || there) && fresh && r.KindBy != apphistory.KindOwner && r.KindBy != apphistory.KindPopcan {
		s.o.Brought(ctx, view(r))
	}
	_ = s.o.Queries.AppJobPrune(ctx, keepJobs)
	s.changed()
}

func word(s string) string {
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			return "unknown"
		}
	}
	if len(s) > 64 {
		return "unknown"
	}
	return s
}

// install takes one job as far as it goes now. fresh says the app was not there before. worker lives on when the job is
// cancelled.
func (s *Service) install(ctx, worker context.Context, r *db.AppJob) (fresh bool, err error) {
	if r.Auto != 0 {
		if !s.o.Auto(ctx) || !s.o.Quiet(ctx) {
			return false, fails(Night)
		}
	}
	if !s.o.Phone.Running() {
		return false, waits(PhoneOff)
	}
	if err := s.free(ctx, r.App); err != nil {
		return false, err
	}
	old, err := s.installed(ctx, r.App)
	if err != nil {
		return false, phoneError(err)
	}
	store := s.store(ctx, r)
	fresh = !has(old, usersOf(*r))
	if r.Begun != "" {
		fresh = r.Begun == begunNew
	}
	if old != nil && r.VersionCode > 0 && !lacks(old, usersOf(*r)) && (old.VersionCode == r.VersionCode || store != nil && r.Begun != "" && old.VersionCode > r.VersionCode) {
		if r.Begun != "" {
			if old.VersionCode != r.VersionCode {
				r.VersionCode, r.VersionName = old.VersionCode, textcap.Line(old.VersionName, 64)
				_ = s.found(ctx, r)
			}
			s.keep(ctx, r.App, s.held(ctx, r, fresh))
			s.permit(ctx, r, fresh)
			return fresh, nil
		}
		if r.Kind != File {
			return false, errAlready
		}
	}
	if r.Kind == Update {
		switch {
		case old == nil:
			return false, fails("removed")
		case (old.Installer == deviceapi.PackagePlayStandIn) != (store != nil):
			return false, fails("other-source")
		}
	}
	if r.Kind != File && old != nil && r.VersionCode > 0 && old.VersionCode > r.VersionCode {
		return fresh, fails("older")
	}
	if old != nil && r.Kind != File {
		if err := s.backup(worker, r); err != nil {
			return fresh, err
		}
		if err := ctx.Err(); err != nil {
			return fresh, err
		}
	}
	if store != nil {
		return fresh, s.byStore(ctx, r, store, fresh)
	}
	held, err := s.uploaded(ctx, r.Upload)
	if err != nil {
		return fresh, phoneError(err)
	}
	if !held {
		if r.Kind == File {
			return fresh, fails("expired")
		}
		if err := s.download(ctx, r); err != nil {
			return fresh, err
		}
	}
	info, old, err := s.read(ctx, r.Upload)
	if errors.Is(err, deviceapi.ErrProtocol) {
		return fresh, fails(string(Unreadable))
	}
	if err != nil {
		return fresh, phoneError(err)
	}
	var signers []string
	if err := json.Unmarshal([]byte(r.Signers), &signers); err != nil {
		return fresh, err
	}
	v := Compare(info, old, r.App, s.o.Arch)
	switch {
	case !v.Installs():
		return fresh, fails(string(v))
	case info.VersionCode != r.VersionCode:
		return fresh, fails("other-version")
	case len(signers) > 0 && !shared(signers, info.Signers):
		return fresh, fails(string(OtherSigner))
	}
	defer s.hold(r.App)()
	if err := s.free(ctx, r.App); err != nil {
		return fresh, err
	}
	if err := s.begin(ctx, r, fresh, Installing); err != nil {
		return fresh, err
	}
	held = s.held(ctx, r, fresh)
	if err := s.phoneInstall(ctx, r, held); err != nil {
		return fresh, err
	}
	s.keep(ctx, r.App, held)
	r.Upload = ""
	s.permit(ctx, r, fresh)
	return fresh, nil
}

// backup copies the phone once for all updates of the next half hour. It comes before the download, since a stopped phone
// forgets the files it got.
func (s *Service) backup(ctx context.Context, r *db.AppJob) error {
	if !s.o.Backs(ctx) || s.o.Now().Sub(s.backed) < backupFor {
		return nil
	}
	if by := s.o.Anyone(); by != "" {
		return waits(by)
	}
	if err := s.o.BeforeUpdate(ctx, "app:"+r.App); errors.Is(err, ErrLater) {
		return waits(Backup)
	} else if err != nil {
		return fails("backup")
	}
	s.backed = s.o.Now()
	return nil
}

// hold tells agents to stay out of the app from before the last look at who uses it until the install ended.
func (s *Service) hold(app string) func() {
	set := func(v string) {
		s.mu.Lock()
		s.holding = v
		s.mu.Unlock()
	}
	set(app)
	return func() { set("") }
}

// Working says that a job is being done now, not that some wait. Once Held is on, a false answer stays false.
func (s *Service) Working() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current != ""
}

// Pending says that a job is being done or comes next; jobs that wait for an app in use or the phone do not count.
func (s *Service) Pending(ctx context.Context) bool {
	if s.Working() {
		return true
	}
	rows, err := s.o.Queries.AppJobActive(ctx)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(rows, func(r db.AppJob) bool { return r.Status != Waiting })
}

func (s *Service) Installing(pkg string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.holding != "" && s.holding == pkg
}

func (s *Service) permit(ctx context.Context, r *db.AppJob, fresh bool) {
	perms := map[string]string{}
	if err := json.Unmarshal([]byte(r.Permissions), &perms); err != nil || !fresh || s.o.Permit == nil {
		return
	}
	for _, g := range slices.Sorted(maps.Keys(perms)) {
		if err := s.o.Permit(ctx, r.App, g, perms[g]); err != nil {
			s.o.Log.Warn("setting a permission of a new app", "app", r.App, "group", g, "err", err)
		}
	}
}

func phoneError(err error) error {
	if c := deviceapi.Code(err); c != "" && c != "busy" && c != "not_ready" {
		return err
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	return waits(PhoneOff)
}

func (s *Service) free(ctx context.Context, app string) error {
	if by := s.o.Busy(ctx, app); by != "" {
		return waits(by)
	}
	return nil
}

func (s *Service) installed(ctx context.Context, app string) (*deviceapi.Package, error) {
	var out *deviceapi.Package
	err := s.o.Phone.Do(ctx, func(c *deviceapi.Client) error {
		ps, err := c.AllPackages(ctx, false)
		if i := slices.IndexFunc(ps, func(p deviceapi.Package) bool { return p.Package == app }); i >= 0 {
			out = &ps[i]
		}
		return err
	})
	return out, err
}

func (s *Service) uploaded(ctx context.Context, upload string) (bool, error) {
	if upload == "" {
		return false, nil
	}
	var us []deviceapi.UploadEntry
	err := s.o.Phone.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		us, err = c.Uploads(ctx)
		return err
	})
	return slices.ContainsFunc(us, func(u deviceapi.UploadEntry) bool { return u.ID == upload && u.Complete }), err
}

type counter struct{ n *atomic.Int64 }

func (c counter) Write(b []byte) (int, error) {
	c.n.Add(int64(len(b)))
	return len(b), nil
}

type fetched struct {
	body    io.ReadCloser
	sha256  string
	size    int64
	code    int64
	name    string
	signers []string
}

func (s *Service) open(ctx context.Context, r *db.AppJob) (fetched, error) {
	if r.Kind == Update {
		u, body, err := s.o.Updates.Open(ctx, r.App)
		if errors.Is(err, appupdates.ErrNotFound) {
			since := max(r.CreatedAt, s.started.Unix())
			if s.o.Now().Unix()-since < int64(sourceWait/time.Second) {
				return fetched{}, waits("source")
			}
			return fetched{}, fails("gone")
		}
		if err != nil {
			return fetched{}, fails(string(catalogue.ReasonUnreachable))
		}
		return fetched{body, u.Version.SHA256, u.Version.Size, u.Version.VersionCode, u.Version.VersionName, u.Version.Signers}, nil
	}
	src, _ := s.o.Source(ctx, r.Source)
	d, ok := src.(catalogue.Downloader)
	if !ok {
		return fetched{}, fails("no-source")
	}
	f, err := d.Open(ctx, r.Ref, r.VersionCode)
	var away *catalogue.UnavailableError
	switch {
	case errors.As(err, &away) && away.Reason == catalogue.ReasonLoading:
		return fetched{}, waits("source")
	case errors.As(err, &away):
		return fetched{}, fails(string(away.Reason))
	case errors.Is(err, catalogue.ErrNotFound):
		return fetched{}, fails("gone")
	case err != nil:
		return fetched{}, err
	}
	if f.Package != r.App {
		_ = f.Body.Close()
		return fetched{}, fails(string(OtherApp))
	}
	return fetched{f.Body, f.SHA256, f.Size, f.Version.Code, f.Version.Name, f.Version.Signers}, nil
}

func (s *Service) download(ctx context.Context, r *db.AppJob) error {
	f, err := s.open(ctx, r)
	if err != nil {
		return err
	}
	defer func() { _ = f.body.Close() }()
	if f.size < 1 || f.size > deviceapi.MaxUploadSize || f.sha256 == "" {
		return fails("checksum")
	}
	s.received.Store(0)
	if r.Size != f.size {
		r.Size = f.size
		if err := s.found(ctx, r); err != nil {
			return err
		}
	}
	if err := s.state(ctx, r, Downloading, ""); err != nil {
		return err
	}
	upload := deviceapi.OwnUpload(r.ID)
	res, err := s.o.Phone.Upload(ctx, deviceapi.UploadHeader{ID: upload, Name: r.App + ".apk", Size: f.size}, io.TeeReader(f.body, counter{&s.received}))
	if err != nil {
		if deviceapi.Code(err) != "" || ctx.Err() != nil {
			return err
		}
		s.discard(ctx, upload)
		if !s.o.Phone.Running() {
			return waits(PhoneOff)
		}
		return fails("download")
	}
	r.Upload = upload
	if res.SHA256 != f.sha256 || res.Size != f.size {
		return fails("checksum")
	}
	signers, err := json.Marshal(f.signers)
	if err != nil {
		return err
	}
	if f.signers == nil {
		signers = []byte("[]")
	}
	r.VersionCode, r.VersionName, r.Sha256, r.Size, r.Signers = f.code, textcap.Line(f.name, 64), f.sha256, f.size, string(signers)
	n, err := s.o.Queries.AppJobFound(ctx, db.AppJobFoundParams{
		Upload: upload, VersionCode: r.VersionCode, VersionName: r.VersionName, Sha256: r.Sha256, Size: r.Size, Signers: r.Signers, Now: s.o.Now().Unix(), ID: r.ID,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		s.discard(ctx, upload)
		return errGone
	}
	return nil
}

func (s *Service) phoneInstall(ctx context.Context, r *db.AppJob, held bool) error {
	events, cancel, err := s.o.Phone.Subscribe(ctx)
	if err != nil {
		return phoneError(err)
	}
	defer cancel()
	job, in := r.Upload, deviceapi.InstallRequest{Uploads: []string{r.Upload}}
	if held {
		grant := false
		in.Grant = &grant
	}
	if err := s.o.Phone.Do(ctx, func(c *deviceapi.Client) error {
		id, err := c.Install(ctx, in)
		job = cmp.Or(id, job)
		return err
	}); err != nil {
		return err
	}
	t := time.NewTimer(installWait)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			return s.settled(ctx, r)
		case ev, ok := <-events:
			if !ok {
				return s.settled(ctx, r)
			}
			if ev.Name != "packages.installed" && ev.Name != "packages.failed" {
				continue
			}
			o, err := deviceapi.DecodePackageOutcome(ev.Data)
			if err != nil || o.ID != job {
				continue
			}
			if ev.Name == "packages.failed" && !o.Installed {
				return fails(word(cmp.Or(o.Code, "refused")))
			}
			return nil
		}
	}
}

func (s *Service) settled(ctx context.Context, r *db.AppJob) error {
	p, err := s.installed(ctx, r.App)
	if err == nil && p != nil && p.VersionCode == r.VersionCode {
		return nil
	}
	return fails("timeout")
}

func (s *Service) store(ctx context.Context, r *db.AppJob) catalogue.Installer {
	if r.Kind == File {
		return nil
	}
	src, ok := s.o.Source(ctx, r.Source)
	if i, is := src.(catalogue.Installer); ok && is {
		return i
	}
	return nil
}

// wanted are the Android profiles an install is for, the main one when it names none.
func wanted(users []int) []int {
	if len(users) == 0 {
		return []int{0}
	}
	return users
}

func has(p *deviceapi.Package, users []int) bool {
	return p != nil && (len(users) == 0 && len(p.Users) > 0 || slices.ContainsFunc(wanted(users), p.In))
}

func lacks(p *deviceapi.Package, users []int) bool {
	return len(users) > 0 && slices.ContainsFunc(users, func(u int) bool { return !p.In(u) })
}

// held says whether the app goes without the permissions Popcan gives by itself. One that was brought that way stays so
// until the owner installs it.
func (s *Service) held(ctx context.Context, r *db.AppJob, fresh bool) bool {
	if fresh {
		return r.Held != 0
	}
	if r.KindBy == apphistory.KindOwner && r.Kind != Update {
		return false
	}
	n, err := s.o.Queries.AppHeldCount(ctx, r.App)
	return err != nil || n > 0
}

func (s *Service) keep(ctx context.Context, app string, held bool) {
	var err error
	if held {
		err = s.o.Queries.AppHeldAdd(ctx, db.AppHeldAddParams{App: app, CreatedAt: s.o.Now().Unix()})
	} else {
		err = s.o.Queries.AppHeldDrop(ctx, app)
	}
	if err != nil {
		s.o.Log.Warn("remembering how an app was installed", "app", app, "err", err)
	}
}

// again lets a job the phone could not take now come back a few times.
func (s *Service) again(id, why string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tries[id]++; s.tries[id] > maxTries {
		return fails(why)
	}
	return waits("source")
}

func (s *Service) storeError(r *db.AppJob, err error) error {
	var away *catalogue.UnavailableError
	var no *catalogue.RefusedError
	switch {
	case errors.Is(err, catalogue.ErrStop):
		return errGone
	case errors.As(err, &away) && away.Reason == catalogue.ReasonPhoneOff:
		return waits(PhoneOff)
	case errors.As(err, &away) && (away.Reason == catalogue.ReasonLoading || away.Reason == catalogue.ReasonLimited):
		return s.again(r.ID, string(away.Reason))
	case errors.As(err, &away):
		return fails(string(away.Reason))
	case errors.As(err, &no):
		return fails(word(no.Code))
	case errors.Is(err, catalogue.ErrInterrupted):
		return s.again(r.ID, "interrupted")
	case errors.Is(err, catalogue.ErrNotFound):
		return fails("gone")
	}
	return err
}

// byStore lets the store's own app install. It downloads and installs in one go, so agents stay out of the app all the while
// and the owner, who can open it any time, stops it.
func (s *Service) byStore(ctx context.Context, r *db.AppJob, i catalogue.Installer, fresh bool) error {
	defer s.hold(r.App)()
	if err := s.free(ctx, r.App); err != nil {
		return err
	}
	o := catalogue.Order{ID: r.ID, Package: r.App, VersionCode: r.VersionCode, Users: usersOf(*r), Held: s.held(ctx, r, fresh)}
	if err := json.Unmarshal([]byte(r.Signers), &o.Signers); err != nil {
		return err
	}
	s.received.Store(0)
	if err := s.begin(ctx, r, fresh, Downloading); err != nil {
		return err
	}
	run, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	var fixed atomic.Bool
	var user atomic.Pointer[string]
	var watch sync.WaitGroup
	watch.Go(func() {
		t := time.NewTicker(s.o.Look)
		defer t.Stop()
		for {
			select {
			case <-run.Done():
				return
			case <-t.C:
			}
			if fixed.Load() {
				return
			}
			if by := s.o.Busy(run, r.App); by != "" && run.Err() == nil {
				user.Store(&by)
				stop(catalogue.ErrStop)
			}
		}
	})
	in, err := i.Install(run, o, func(p catalogue.Progress) {
		s.received.Store(p.Received)
		if p.Total > 0 && p.Total != r.Size {
			r.Size = p.Total
			_ = s.found(ctx, r)
		}
		if p.Fixed && !fixed.Swap(true) {
			_ = s.state(ctx, r, Installing, "")
		}
	})
	stop(nil)
	watch.Wait()
	if by := user.Load(); by != nil && errors.Is(err, catalogue.ErrStop) {
		return waits(*by)
	}
	if err != nil {
		if ctx.Err() != nil && !errors.Is(err, catalogue.ErrStop) {
			return err
		}
		now := s.landed(context.WithoutCancel(ctx), r, fresh)
		if now == nil {
			return s.storeError(r, err)
		}
		if !errors.Is(err, catalogue.ErrStop) {
			err = s.storeError(r, err)
			why, failed := errors.AsType[fails](err)
			if !failed {
				return err
			}
			s.keep(ctx, r.App, o.Held)
			s.permit(ctx, r, now.In(0) && slices.Contains(wanted(o.Users), 0))
			return partly{why}
		}
	}
	ctx = context.WithoutCancel(ctx)
	if in.VersionCode > 0 && in.VersionCode != r.VersionCode {
		r.VersionCode, r.VersionName = in.VersionCode, textcap.Line(in.VersionName, 64)
		if err := s.found(ctx, r); err != nil {
			return err
		}
	}
	s.keep(ctx, r.App, o.Held)
	s.permit(ctx, r, fresh && slices.Contains(wanted(o.Users), 0))
	return nil
}

// landed is the app when a failed or stopped install brought it all the same.
func (s *Service) landed(ctx context.Context, r *db.AppJob, fresh bool) *deviceapi.Package {
	if !fresh {
		return nil
	}
	if p, err := s.installed(ctx, r.App); err == nil && has(p, usersOf(*r)) {
		return p
	}
	return nil
}

func (s *Service) found(ctx context.Context, r *db.AppJob) error {
	_, err := s.o.Queries.AppJobFound(ctx, db.AppJobFoundParams{
		Upload: r.Upload, VersionCode: r.VersionCode, VersionName: r.VersionName, Sha256: r.Sha256, Size: r.Size, Signers: r.Signers, Now: s.o.Now().Unix(), ID: r.ID,
	})
	return err
}
