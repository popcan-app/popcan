package serverapps

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	// AwayDays is how long an app that was put away stays when the owner says nothing else, 0 for ever.
	AwayDays    = 0
	MaxAwayDays = 3650
	// awaySoon is how long before its end the owner hears of it.
	awaySoon = 7 * 24 * time.Hour
	day      = 24 * time.Hour

	wayOut  = "out"
	wayBack = "back"
	// awayGoes is the end of one that is being deleted for good. Nothing takes that back.
	awayGoes = 1
)

// ServerAppAway is an app that was put away: its last copy is all there is of it.
type ServerAppAway struct {
	ID    string `json:"id"`
	App   string `json:"app" doc:"The id it had, and has again once it is back"`
	Title string `json:"title"`
	Icon  string `json:"icon"`
	// IconPath is the picture of the shop for its name.
	IconPath string   `json:"iconPath,omitempty" doc:"Its icon as WebP, a path of this server; absent when the shop has none for this name"`
	Images   []string `json:"images" doc:"What it ran, as name:tag"`
	Machine  string   `json:"machine" doc:"The id of the machine it was on; empty is the one of the server"`
	Was      State    `json:"was" enum:"running,stopped,failing" doc:"How it was. One that was failing comes back stopped"`
	Code     string   `json:"code" doc:"Why it was failing"`
	Put      int64    `json:"put"`
	Days     int64    `json:"days" doc:"How long it stays, 0 for ever"`
	Until    int64    `json:"until" doc:"When it is deleted for good by itself, 0 never"`
	Copy     string   `json:"copy" doc:"The id of its last copy"`
	Copied   int64    `json:"copied"`
	Proved   bool     `json:"proved" doc:"The last copy was put back once and came out whole"`
	Size     int64    `json:"size" doc:"The size of its data in bytes"`
	Going    bool     `json:"going" doc:"It is being deleted for good. That goes on by itself until it is done"`
	// Taken says that an app of its name is here, which has to go first.
	Taken bool       `json:"taken" doc:"Another app has its name now. It comes back once that one is put away or deleted"`
	Way   string     `json:"way" enum:",out,back" doc:"out while what is left of it on its machine goes, back while it is brought back"`
	Job   *ServerJob `json:"job,omitempty" doc:"The job that does that; without a way the one that did not bring it back"`
}

type ServerAppAwayDetail struct {
	ServerAppAway
	Copies  []ServerAppCopy   `json:"copies" doc:"All its copies, the newest first"`
	Missing bool              `json:"missing" doc:"Its last copy is in no place Popcan knows now. A place of the backups may be away or not in use"`
	Secrets []ServerAppSecret `json:"secrets" doc:"Its passwords; one that is gone has to be given again to bring it back"`
	Shared  []string          `json:"shared" doc:"The shared folders it uses. They were not touched"`
	Buckets []ServerAppBucket `json:"buckets,omitempty" doc:"Its files in buckets. They stay where they are and come back with it; those on servers of the owner go when it is deleted for good"`
}

type ServerAppPutAway struct {
	Days *int64 `json:"days,omitempty" minimum:"0" maximum:"3650" doc:"How long it stays, 0 for ever, also without it"`
	AsIs bool   `json:"asIs,omitempty" doc:"Put it away also when files cannot be read or its copy does not come back whole in the trial"`
}

type ServerAppKeepAway struct {
	Days int64 `json:"days" minimum:"0" maximum:"3650" doc:"How long it stays from now on, 0 for ever"`
}

type ServerAppBringAway struct {
	Copy    string            `json:"copy,omitempty" maxLength:"64" doc:"One of its copies; empty is the last"`
	Machine string            `json:"machine,omitempty" maxLength:"40" doc:"The machine it comes to; empty is the one it was on, or that of the server when that is gone"`
	Secrets map[string]string `json:"secrets,omitempty" doc:"Passwords that are gone from the Stash"`
}

// ServerAppAwayLook is what putting an app away would mean now.
type ServerAppAwayLook struct {
	Size     int64    `json:"size" doc:"What its data takes, in bytes; 0 when that is not known"`
	Frees    int64    `json:"frees" doc:"How much room its machine has afterwards, in bytes, without the images"`
	Places   []string `json:"places" doc:"The places of the backups the copy goes to"`
	OnlyHere bool     `json:"onlyHere" doc:"The copy lies on this server alone, and is lost with it"`
	Copies   int      `json:"copies" doc:"How many copies there are already. They stay with it"`
	Last     int64    `json:"last" doc:"When the newest of them was made, 0 without one"`
	Shared   []string `json:"shared" doc:"The shared folders it uses, which are not touched"`
	Days     int64    `json:"days" doc:"How long it stays when nothing else is said"`
	Broken   bool     `json:"broken" doc:"It can only be put away as it is"`
	NoNew    bool     `json:"noNew" doc:"Its data is not here, so the newest copy there is becomes the last"`
	Problem  string   `json:"problem,omitempty" enum:"off,place,room,machine,no-data" doc:"Why it cannot be put away now. no-data: there is neither data nor a copy"`
}

type AwayService interface {
	LookAway(ctx context.Context, app string) (ServerAppAwayLook, error)
	PutAway(ctx context.Context, app string, in ServerAppPutAway, by By) (ServerJob, error)
	Away(ctx context.Context) ([]ServerAppAway, error)
	GetAway(ctx context.Context, id string) (ServerAppAwayDetail, error)
	KeepAway(ctx context.Context, id string, days int64, by By) (ServerAppAway, error)
	BringAway(ctx context.Context, id string, in ServerAppBringAway, by By) (ServerJob, error)
	DeleteAway(ctx context.Context, id string, by By) error
}

// awayData is what the jobs that put an app away and bring it back have to know.
type awayData struct {
	ID     string `json:"id"`
	Days   int64  `json:"days,omitempty"`
	AsIs   bool   `json:"asIs,omitempty"`
	Kept   string `json:"kept,omitempty"`
	Proved bool   `json:"proved,omitempty"`
}

// awayKept are the rows of an app that was put away, without its secrets.
type awayKept struct {
	App   db.ServerApp
	Plans []db.ServerAppPlan
	// Ports are those of its further pages.
	Ports  []db.ServerAppPagePort
	People []string
	Recipe *db.ServerAppRecipe
	Setup  *db.ServerAppSetup
	// Cookies and Paths are what the door learned of its pages.
	Cookies []string
	Paths   []db.DoorPathsRow
	// Logins are the names the people sign in with. Their passwords are among the secrets.
	Logins map[string]string
	// Joined is since when each of them is, SignIn and Settings what became of the arrangement.
	Joined   map[string]int64
	SignIn   *db.ServerAppSignIn
	Settings []db.ServerAppSetting
	// Copies is the plan of its copies, Places those they went to when they were not those of Popcan.
	Copies string
	Places []string
}

func (k awayKept) runs() *kept {
	i := slices.IndexFunc(k.Plans, func(p db.ServerAppPlan) bool { return p.Hash == k.App.Plan })
	if i < 0 {
		return nil
	}
	return opened(&k.Plans[i])
}

func awayRows(r db.ServerAppsAway) (awayKept, error) {
	var k awayKept
	err := json.Unmarshal([]byte(r.Kept), &k)
	return k, err
}

func awayUntil(now time.Time, days int64) int64 {
	if days == 0 {
		return 0
	}
	return now.Add(time.Duration(days) * day).Unix()
}

// lastOf is the newest copy that is whole, or else the newest one.
func lastOf(all []ServerAppCopy) *ServerAppCopy {
	done := slices.DeleteFunc(slices.Clone(all), func(c ServerAppCopy) bool { return c.Status != "done" })
	if i := slices.IndexFunc(done, func(c ServerAppCopy) bool { return c.Unread == 0 }); i >= 0 {
		return &done[i]
	}
	if len(done) > 0 {
		return &done[0]
	}
	return nil
}

// dataMissing says that a machine that answers has nothing of the app, or is gone.
func (m *Manager) dataMissing(ctx context.Context, r record) (bool, error) {
	if gone, err := lost(ctx, m.o.Store.Q, r.Machine); err != nil || gone {
		return gone, err
	}
	err := m.present(ctx, r)
	if errors.Is(err, ErrNoData) {
		return true, nil
	}
	return false, err
}

// awayNeeds is what a new copy takes on the disk of the server at most: what is there beyond the newest one.
func (m *Manager) awayNeeds(ctx context.Context, app string, size int64) (need int64, fits bool, err error) {
	st, err := m.o.Copier.List(ctx, app)
	if err != nil {
		return 0, false, err
	}
	if len(st.Plan.Places) > 0 && !slices.Contains(st.Plan.Places, "here") {
		return 0, true, nil
	}
	need = size
	if i := slices.IndexFunc(st.Copies, func(c ServerAppCopy) bool { return c.Status == "done" }); i >= 0 {
		need = max(size-st.Copies[i].Size, 0)
	}
	c, ok := m.o.Copier.(SharedCopier)
	if !ok {
		return need, true, nil
	}
	free := c.RoomFor(ctx, app)
	return need, need == 0 || free <= 0 || need <= free-sharedSpare, nil
}

func (m *Manager) LookAway(ctx context.Context, app string) (ServerAppAwayLook, error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return ServerAppAwayLook{}, err
	}
	if m.o.Copier == nil {
		return ServerAppAwayLook{}, ErrNotBuilt
	}
	if !mayGoAway(r.ServerApp) || r.runs == nil {
		return ServerAppAwayLook{}, ErrState
	}
	st, err := m.o.Copier.List(ctx, app)
	if err != nil {
		return ServerAppAwayLook{}, err
	}
	m.mu.Lock()
	size := m.sizes[app].own
	m.mu.Unlock()
	need, fits, err := m.awayNeeds(ctx, app, size)
	if err != nil {
		return ServerAppAwayLook{}, err
	}
	out := ServerAppAwayLook{
		Size: size, Frees: size, Places: append([]string{}, st.Plan.Places...), Shared: sharedOf(r.runs.plan), Days: AwayDays, Broken: isBroken(r.ServerApp), Problem: st.Problem,
	}
	if r.Machine == "" {
		out.Frees = max(size-need, 0)
	}
	out.OnlyHere = !slices.ContainsFunc(out.Places, func(p string) bool { return p != "here" })
	for _, c := range st.Copies {
		if c.Status == "done" {
			out.Copies++
			out.Last = max(out.Last, c.Created)
		}
	}
	missing, err := m.dataMissing(ctx, r)
	switch {
	case err != nil:
		return ServerAppAwayLook{}, err
	case missing && out.Copies == 0:
		out.Problem = CodeNoData
	case missing:
		out.NoNew, out.Problem, out.Frees = true, "", 0
	case out.Problem == "" && !fits:
		out.Problem = "room"
	case out.Problem == "" && m.isAway(r.Machine):
		out.Problem = "machine"
	}
	return out, nil
}

func mayGoAway(r db.ServerApp) bool {
	return r.Plan != "" && slices.Contains([]State{Running, Starting, Failing, Stopped}, State(r.State))
}

// PutAway makes a last copy, proves it, and takes the app and its folders from its machine. Shared folders stay as they are.
func (m *Manager) PutAway(ctx context.Context, app string, in ServerAppPutAway, by By) (ServerJob, error) {
	if !by.Owner {
		return ServerJob{}, ErrYes
	}
	days := int64(AwayDays)
	if in.Days != nil {
		days = *in.Days
	}
	if days < 0 || days > MaxAwayDays {
		return ServerJob{}, ErrInvalid
	}
	if m.o.Copier == nil {
		return ServerJob{}, ErrNotBuilt
	}
	r, err := m.find(ctx, app)
	if err != nil {
		return ServerJob{}, err
	}
	if r.runs == nil {
		return ServerJob{}, ErrState
	}
	missing, err := m.dataMissing(ctx, r)
	if err != nil {
		return ServerJob{}, err
	}
	st, err := m.o.Copier.List(ctx, app)
	if err != nil {
		return ServerJob{}, err
	}
	kept := ""
	if !missing && (st.Problem == "off" || st.Problem == "place") {
		return ServerJob{}, ErrNoPlace
	}
	if missing {
		last := lastOf(st.Copies)
		if last == nil {
			return ServerJob{}, ErrNoData
		}
		kept = last.ID
	}
	j, err := m.write(ctx, app, PutAway, by, func(_ *db.Queries, now db.ServerApp) (jobData, error) {
		if !mayGoAway(now) || now.Plan != r.Plan || isBroken(now) && !in.AsIs {
			return jobData{}, ErrState
		}
		return jobData{
			Plan: now.Plan, Old: now.Plan, Placement: now.Placement, Wanted: now.Wanted == 1, Was: State(now.State), Copy: &copyData{Trigger: CopyByHand},
			Away: &awayData{ID: ids.New(spec.AwayID), Days: days, AsIs: in.AsIs, Kept: kept},
		}, nil
	})
	if err == nil {
		m.o.Decided(ctx, app)
		m.setupSaid(ctx, app)
	}
	return j, err
}

func (m *Manager) awayOf(ctx context.Context, r db.ServerAppsAway) (ServerAppAway, error) {
	k, err := awayRows(r)
	if err != nil {
		return ServerAppAway{}, err
	}
	out := ServerAppAway{
		ID: r.ID, App: r.App, Title: r.Title, Images: []string{}, Machine: r.Machine, Was: State(r.Was), Code: r.Code, Put: r.PutAt, Days: r.Days, Until: r.Until,
		Copy: r.Copy, Copied: r.CopiedAt, Proved: r.Proved == 1, Size: r.Size, Way: r.Way, Going: r.Until == awayGoes, IconPath: m.iconPath(ctx, r.App),
	}
	if p := k.runs(); p != nil {
		out.Icon = p.plan.Icon
		for _, s := range p.plan.Services {
			out.Images = append(out.Images, s.Image.String())
		}
	}
	row, err := some(m.o.Store.Q.ServerAppGet(ctx, r.App))
	if err != nil {
		return out, err
	}
	out.Taken = row != nil && r.Way != wayBack
	if r.Job != "" {
		j, err := some(m.o.Store.Q.ServerJobGet(ctx, r.Job))
		if err != nil {
			return out, err
		}
		if j != nil {
			x := m.job(*j)
			out.Job = &x
		}
	}
	return out, nil
}

func (m *Manager) Away(ctx context.Context) ([]ServerAppAway, error) {
	rows, err := m.o.Store.Q.ServerAppsAway(ctx)
	if err != nil {
		return nil, err
	}
	out := []ServerAppAway{}
	for _, r := range rows {
		x, err := m.awayOf(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}

// awayCopied is the name its copies have now.
func awayCopied(r db.ServerAppsAway) string {
	if r.Way == wayBack {
		return r.App
	}
	return spec.AwayOf(r.ID)
}

func (m *Manager) GetAway(ctx context.Context, id string) (ServerAppAwayDetail, error) {
	r, err := found(m.o.Store.Q.ServerAppAwayGet(ctx, id))
	if err != nil {
		return ServerAppAwayDetail{}, err
	}
	out := ServerAppAwayDetail{Copies: []ServerAppCopy{}, Secrets: []ServerAppSecret{}, Shared: []string{}}
	if out.ServerAppAway, err = m.awayOf(ctx, r); err != nil {
		return out, err
	}
	if m.o.Copier != nil {
		st, err := m.o.Copier.List(ctx, awayCopied(r))
		if err != nil {
			return out, err
		}
		out.Copies = st.Copies
	}
	out.Missing = !slices.ContainsFunc(out.Copies, func(c ServerAppCopy) bool { return c.ID == r.Copy && c.Status == "done" })
	k, err := awayRows(r)
	if err != nil {
		return out, err
	}
	p := k.runs()
	if p == nil {
		return out, nil
	}
	out.Shared, out.Buckets = sharedOf(p.plan), m.bucketsOf(ctx, spec.AwayOf(r.ID), p.plan)
	gone, err := m.awayGone(ctx, r.ID)
	if err != nil {
		return out, err
	}
	for _, s := range p.plan.Secrets {
		is, had := gone[s.Name]
		out.Secrets = append(out.Secrets, ServerAppSecret{Name: s.Name, Ask: s.Ask, Given: had && !is, Gone: is})
	}
	return out, nil
}

// awayGone has the passwords of the app itself, true for those somebody deleted in the Stash.
func (m *Manager) awayGone(ctx context.Context, id string) (map[string]bool, error) {
	rows, err := m.o.Store.Q.ServerAppAwaySecrets(ctx, id)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, x := range rows {
		if x.Person != "" {
			continue
		}
		_, err := m.o.Secrets.Value(ctx, x.Secret, reader)
		if err != nil && !errors.Is(err, secrets.ErrNotFound) {
			return nil, err
		}
		out[x.Name] = err != nil
	}
	return out, nil
}

func (m *Manager) KeepAway(ctx context.Context, id string, days int64, by By) (ServerAppAway, error) {
	switch {
	case !by.Owner:
		return ServerAppAway{}, ErrYes
	case days < 0 || days > MaxAwayDays:
		return ServerAppAway{}, ErrInvalid
	}
	err := m.o.Store.Tx(ctx, func(q *db.Queries) error {
		r, err := found(q.ServerAppAwayGet(ctx, id))
		if err == nil && r.Until == awayGoes {
			err = ErrState
		}
		if err == nil {
			_, err = q.ServerAppAwayKeep(ctx, db.ServerAppAwayKeepParams{Days: days, Until: awayUntil(m.o.Now(), days), ID: id})
		}
		return err
	})
	if err != nil {
		return ServerAppAway{}, err
	}
	m.ring()
	r, err := found(m.o.Store.Q.ServerAppAwayGet(ctx, id))
	if err != nil {
		return ServerAppAway{}, err
	}
	return m.awayOf(ctx, r)
}

// BringAway makes the app again as it was: its row, its plans, its sign-in and who may open it come in one step with the job,
// its data and its own files with the job. When that fails it is put away as before.
func (m *Manager) BringAway(ctx context.Context, id string, in ServerAppBringAway, by By) (ServerJob, error) {
	if !by.Owner {
		return ServerJob{}, ErrYes
	}
	if m.o.Copier == nil {
		return ServerJob{}, ErrNotBuilt
	}
	a, err := found(m.o.Store.Q.ServerAppAwayGet(ctx, id))
	if err != nil {
		return ServerJob{}, err
	}
	if !rests(a) {
		return ServerJob{}, ErrBusy
	}
	k, err := awayRows(a)
	if err != nil {
		return ServerJob{}, err
	}
	c, err := m.copyOf(ctx, spec.AwayOf(id), cmp.Or(in.Copy, a.Copy))
	if errors.Is(err, ErrNotFound) {
		err = ErrNoData
	}
	if err != nil {
		return ServerJob{}, err
	}
	r := record{ServerApp: k.App, runs: k.runs()}
	if r.runs == nil {
		return ServerJob{}, spec.ErrPlan
	}
	to, err := m.chosen(ctx, r, r.runs.plan, in.Machine)
	if err != nil {
		return ServerJob{}, err
	}
	made, version := "", m.copyVersion(ctx, a.App, c)
	if !slices.ContainsFunc(k.Plans, func(p db.ServerAppPlan) bool { return p.Hash == c.Plan }) {
		made = m.remade(ctx, a.App, c)
	}
	if err := m.giveAway(ctx, a, r.runs.plan, in.Secrets); err != nil {
		return ServerJob{}, err
	}
	if err := m.strangers(ctx, a.ID); err != nil {
		return ServerJob{}, err
	}
	if m.held(ctx, a.App) {
		return ServerJob{}, ErrState
	}
	var row db.ServerJob
	err = m.o.Store.Tx(ctx, func(q *db.Queries) error {
		now, err := found(q.ServerAppAwayGet(ctx, id))
		if err != nil {
			return err
		}
		if !rests(now) {
			return ErrBusy
		}
		at := a.Machine
		if gone, err := lost(ctx, q, at); err != nil {
			return err
		} else if gone {
			at = ""
		}
		if to != nil {
			at = key(*to)
		}
		if err := m.unfold(ctx, q, a, k, at); err != nil {
			return err
		}
		row, err = m.writeIn(ctx, q, a.App, Restore, by, func(q *db.Queries, now db.ServerApp) (jobData, error) {
			d := jobData{Plan: now.Plan, Old: now.Plan, Was: Removed, Away: &awayData{ID: a.ID}, Copy: &copyData{ID: c.ID, Again: true, Fresh: true, At: at}}
			if seatAway(ctx, q, now.Seat) == nil {
				left, err := forgotten(ctx, q, now.Seat)
				if err != nil {
					return d, err
				}
				if !left {
					d.Copy.Seat = now.Seat
				}
			}
			d.Wanted = State(a.Was) == Running || State(a.Was) == Failing && c.ID != a.Copy
			if err := takesPlan(ctx, q, a.App, c, made, version, m.o.Now().Unix(), &d); err != nil {
				return d, err
			}
			if err := newestPlan(ctx, q, a.App, d.Plan, m.o.Now().Unix()); err != nil {
				return d, err
			}
			if at != "" {
				if row, err := some(q.MachineGet(ctx, at)); err != nil || row == nil || row.State != joined {
					return d, firstOf(err, ErrFit)
				}
			}
			d.Placement, err = q.ServerAppPlacementNext(ctx, a.App)
			return d, err
		})
		if err != nil {
			return err
		}
		_, err = q.ServerAppAwayWay(ctx, db.ServerAppAwayWayParams{Way: wayBack, Job: row.ID, ID: a.ID})
		return err
	})
	if err != nil {
		return ServerJob{}, err
	}
	m.kick()
	return m.job(row), nil
}

// rests says that no job works on it and nobody deletes it.
func rests(a db.ServerAppsAway) bool { return a.Way == "" && a.Until != awayGoes }

// newestPlan lets the plan an app comes back with count as its newest, so that nothing seems to wait.
func newestPlan(ctx context.Context, q *db.Queries, app, hash string, now int64) error {
	newest, err := q.ServerAppPlanNewest(ctx, app)
	if err != nil || newest.Hash == hash {
		return err
	}
	x, err := q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: app, Hash: hash})
	if err != nil {
		return err
	}
	return q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: app, Hash: hash, Plan: x.Plan, Tree: x.Tree, CreatedAt: max(now, newest.CreatedAt+1)})
}

// giveAway keeps passwords the owner gives again. One that is still there is not changed: the data of the app knows it.
func (m *Manager) giveAway(ctx context.Context, a db.ServerAppsAway, p spec.Plan, given map[string]string) error {
	if len(given) > MaxSecrets {
		return ErrInvalid
	}
	gone, err := m.awayGone(ctx, a.ID)
	if err != nil {
		return err
	}
	for name, v := range given {
		known := slices.ContainsFunc(p.Secrets, func(s spec.Secret) bool { return s.Name == name })
		if is, had := gone[name]; !known || had && !is || v == "" || len(v) > maxSecret || !utf8.ValidString(v) || slices.Contains([]byte(v), 0) {
			return ErrInvalid
		}
	}
	for name, v := range given {
		s := secrets.Secret{Kind: secrets.KindPassword, Name: textcap.Line(p.Title, 80) + " " + name, Value: v, Private: true}
		if i := slices.IndexFunc(p.Secrets, func(x spec.Secret) bool { return x.Name == name }); p.Admin != nil && p.Admin.Password == p.Secrets[i].Ref {
			s.Username = p.Admin.Login
		}
		now, err := m.o.Secrets.Put(ctx, "", s)
		if err == nil {
			err = m.o.Store.Q.ServerAppAwaySecretPut(ctx, db.ServerAppAwaySecretPutParams{Away: a.ID, Name: name, Secret: now})
		}
		if err != nil {
			return err
		}
		gone[name] = false
	}
	for _, s := range p.Secrets {
		if is, had := gone[s.Name]; is || !had && s.Ask != "" {
			return ErrValue
		}
	}
	return nil
}

// strangers drops the sign-ins of people who are no longer here.
func (m *Manager) strangers(ctx context.Context, id string) error {
	rows, err := m.o.Store.Q.ServerAppAwaySecrets(ctx, id)
	if err != nil {
		return err
	}
	for _, x := range rows {
		if x.Person == "" {
			continue
		}
		at, err := some(m.o.Store.Q.PersonGet(ctx, x.Person))
		if err != nil {
			return err
		}
		if at != nil {
			continue
		}
		if err := m.dropAwaySecret(ctx, x); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) dropAwaySecret(ctx context.Context, x db.ServerAppAwaySecret) error {
	if err := m.o.Secrets.Delete(ctx, x.Secret); err != nil && !errors.Is(err, secrets.ErrNotFound) {
		return err
	}
	_, err := m.o.Store.Q.ServerAppAwaySecretDelete(ctx, db.ServerAppAwaySecretDeleteParams{Away: x.Away, Person: x.Person, Name: x.Name})
	return err
}

// DeleteAway is the end of an app that was put away: its copies, its passwords and what Popcan knew of it.
func (m *Manager) DeleteAway(ctx context.Context, id string, by By) error {
	if !by.Owner {
		return ErrYes
	}
	return m.dropAway(ctx, id)
}

func (m *Manager) dropAway(ctx context.Context, id string) error {
	if m.o.Copier == nil {
		return ErrNotBuilt
	}
	q := m.o.Store.Q
	err := m.o.Store.Tx(ctx, func(q *db.Queries) error {
		a, err := found(q.ServerAppAwayGet(ctx, id))
		if err == nil && a.Way != "" {
			err = ErrBusy
		}
		if err == nil {
			// Whatever cuts this, it goes on by itself, and half of an app does not come back.
			_, err = q.ServerAppAwayKeep(ctx, db.ServerAppAwayKeepParams{Days: a.Days, Until: awayGoes, ID: id})
		}
		return err
	})
	if err != nil {
		return err
	}
	if err := m.endBuckets(ctx, spec.AwayOf(id), false); err != nil {
		return err
	}
	rows, err := q.ServerAppAwaySecrets(ctx, id)
	if err != nil {
		return err
	}
	for _, x := range rows {
		if err := m.dropAwaySecret(ctx, x); err != nil {
			return err
		}
	}
	if err := m.o.Copier.Forget(ctx, spec.AwayOf(id)); err != nil {
		return err
	}
	if _, err := q.ServerAppAwayDelete(ctx, id); err != nil {
		return err
	}
	m.ring()
	return nil
}
