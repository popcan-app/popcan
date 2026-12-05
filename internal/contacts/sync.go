package contacts

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	RulePopcan = "popcan"
	RuleDevice = "device"
	RuleNewest = "newest"
	maxDevice  = 100
)

var Rules = []string{RulePopcan, RuleDevice, RuleNewest}

type ContactSyncDevice struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Connected  bool   `json:"connected"`
	Supported  bool   `json:"supported"`
	Visibility bool   `json:"visibility"`
	Enabled    bool   `json:"enabled"`
	Count      int    `json:"count"`
	SyncedAt   int64  `json:"syncedAt"`
	Error      string `json:"error,omitempty"`
}

type ContactAppAccess struct {
	Package   string   `json:"package"`
	Label     string   `json:"label"`
	Mode      string   `json:"mode" enum:"all,none,some"`
	Contacts  []string `json:"contacts"`
	Groups    []string `json:"groups"`
	Installed bool     `json:"installed"`
	Visible   *int     `json:"visible,omitempty"`
}

type ContactDeviceApps struct {
	Device    string             `json:"device"`
	Supported bool               `json:"supported"`
	Ready     bool               `json:"ready"`
	Apps      []ContactAppAccess `json:"apps"`
}

type ContactVisibilityInput struct {
	Mode     string   `json:"mode" enum:"all,none,some"`
	Contacts []string `json:"contacts,omitempty" maxItems:"10000"`
	Groups   []string `json:"groups,omitempty" maxItems:"500"`
}

type Sync interface {
	Kick()
	SyncNow(ctx context.Context) (ContactSyncResult, error)
	PushOne(ctx context.Context, device, id string) error
	Devices(ctx context.Context) ([]ContactSyncDevice, error)
	Apps(ctx context.Context, device string) (ContactDeviceApps, error)
	SetVisibility(ctx context.Context, device, pkg string, in ContactVisibilityInput) (ContactAppAccess, error)
}

type DeviceChange struct {
	LocalID      string
	LocalVersion string
	ID           string
	Version      string
	Deleted      bool
	HasGroups    bool
	Contact      ContactInput
}

type DeviceAck struct {
	LocalID      string
	LocalVersion string
	ID           string
	Version      string
	Delete       bool
}

type DeviceEntry struct {
	LocalID string
	ID      string
	Version string
}

type Pushed struct {
	ID      string
	LocalID string
	Version int64
	Deleted bool
}

type DeviceState struct {
	Enabled bool
	Listed  bool
	DirtyAt int64
}

func cleanDevice(d string) string { return textcap.Line(d, maxDevice) }

func (s *Service) Available() bool { return s.syncer() != nil }

func (s *Service) DeviceState(ctx context.Context, device string) (DeviceState, error) {
	device = cleanDevice(device)
	if err := s.st.Q.ContactSyncDeviceEnsure(ctx, device); err != nil {
		return DeviceState{}, err
	}
	r, err := s.st.Q.ContactSyncDeviceGet(ctx, device)
	if err != nil {
		return DeviceState{}, err
	}
	return DeviceState{Enabled: r.Enabled == 1, Listed: r.Listed == 1, DirtyAt: r.DirtyAt}, nil
}

func (s *Service) MarkDirty(ctx context.Context, device string) {
	device = cleanDevice(device)
	_ = s.st.Q.ContactSyncDeviceEnsure(ctx, device)
	_ = s.st.Q.ContactSyncDeviceDirty(ctx, db.ContactSyncDeviceDirtyParams{DirtyAt: s.now().Unix(), Device: device})
}

func (s *Service) SetListed(ctx context.Context, device string, listed bool) error {
	return s.st.Q.ContactSyncDeviceListed(ctx, db.ContactSyncDeviceListedParams{Listed: b2i(listed), Device: cleanDevice(device)})
}

func (s *Service) FinishSync(ctx context.Context, device, errCode string, seenDirty int64) {
	_ = s.st.Q.ContactSyncDeviceEnsure(ctx, cleanDevice(device))
	_ = s.st.Q.ContactSyncDeviceDone(ctx, db.ContactSyncDeviceDoneParams{SyncedAt: s.now().Unix(), Error: textcap.Line(errCode, 40), Seen: seenDirty, Device: cleanDevice(device)})
}

func (s *Service) SetDeviceSync(ctx context.Context, device string, enabled bool) error {
	device = cleanDevice(device)
	if device == "" {
		return ErrInvalid
	}
	if err := s.st.Q.ContactSyncDeviceEnsure(ctx, device); err != nil {
		return err
	}
	if err := s.st.Q.ContactSyncDeviceEnable(ctx, db.ContactSyncDeviceEnableParams{Enabled: b2i(enabled), Device: device}); err != nil {
		return err
	}
	if !enabled {
		_ = s.SetListed(ctx, device, false)
	}
	s.changed()
	return nil
}

func (s *Service) Outgoing(ctx context.Context, device string, limit int) ([]ContactItem, []string, error) {
	device = cleanDevice(device)
	rows, err := s.st.Q.ContactSyncOutgoing(ctx, db.ContactSyncOutgoingParams{Device: device, Lim: int64(limit)})
	if err != nil {
		return nil, nil, err
	}
	items := make([]ContactItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, toItem(r))
	}
	gone, err := s.st.Q.ContactSyncGone(ctx, db.ContactSyncGoneParams{Device: device, Limit: int64(limit)})
	return items, gone, err
}

func (s *Service) RecordPushed(ctx context.Context, device string, items []Pushed) error {
	device = cleanDevice(device)
	return s.st.Tx(ctx, func(q *db.Queries) error {
		for _, p := range items {
			var err error
			if p.Deleted {
				err = q.ContactSyncDelete(ctx, db.ContactSyncDeleteParams{Device: device, ContactID: p.ID})
			} else {
				err = q.ContactSyncPut(ctx, db.ContactSyncPutParams{Device: device, ContactID: p.ID, LocalID: p.LocalID, Version: p.Version})
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) Reconcile(ctx context.Context, device string, entries []DeviceEntry) ([]string, error) {
	device = cleanDevice(device)
	var gone []string
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		gone = nil
		if err := q.ContactSyncClear(ctx, device); err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, e := range entries {
			if e.ID == "" || seen[e.ID] {
				continue
			}
			seen[e.ID] = true
			_, err := q.ContactGet(ctx, e.ID)
			if errors.Is(err, sql.ErrNoRows) {
				gone = append(gone, e.ID)
				continue
			}
			if err != nil {
				return err
			}
			v, _ := strconv.ParseInt(e.Version, 10, 64)
			if err := q.ContactSyncPut(ctx, db.ContactSyncPutParams{Device: device, ContactID: e.ID, LocalID: e.LocalID, Version: v}); err != nil {
				return err
			}
		}
		if err := q.ContactSyncDeviceEnsure(ctx, device); err != nil {
			return err
		}
		return q.ContactSyncDeviceListed(ctx, db.ContactSyncDeviceListedParams{Listed: 1, Device: device})
	})
	return gone, err
}

func (s *Service) conflictRule(ctx context.Context) string {
	r := s.setting(ctx, SettingConflict)
	if !slices.Contains(Rules, r) {
		return RuleNewest
	}
	return r
}

func (s *Service) SyncedCount(ctx context.Context, device string) (int, error) {
	n, err := s.st.Q.ContactSyncCount(ctx, cleanDevice(device))
	return int(n), err
}

type pullRun struct {
	device  string
	rule    string
	dirtyAt int64
	shared  []string
}

func (r pullRun) narrow(labels, had []string) []string {
	out := make([]string, 0, len(labels))
	for _, l := range labels {
		if !slices.Contains(r.shared, l) || slices.Contains(had, l) {
			out = append(out, l)
		}
	}
	return out
}

func (s *Service) ApplyPulled(ctx context.Context, device string, changes []DeviceChange) ([]DeviceAck, ContactSyncResult, error) {
	run := pullRun{device: cleanDevice(device), rule: s.conflictRule(ctx), shared: SharedLabels(s.setting(ctx, SettingLabels))}
	if st, err := s.st.Q.ContactSyncDeviceGet(ctx, run.device); err == nil {
		run.dirtyAt = st.DirtyAt
	}
	var acks []DeviceAck
	var res ContactSyncResult
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		acks, res = nil, ContactSyncResult{}
		total, err := q.ContactCount(ctx)
		if err != nil {
			return err
		}
		for _, c := range changes {
			a, err := s.applyOne(ctx, q, run, c, &res, &total)
			if err != nil {
				return err
			}
			if a != nil {
				acks = append(acks, *a)
			}
		}
		return nil
	})
	if err != nil {
		return nil, ContactSyncResult{}, err
	}
	return acks, res, nil
}

func (s *Service) applyOne(ctx context.Context, q *db.Queries, run pullRun, c DeviceChange, res *ContactSyncResult, total *int64) (*DeviceAck, error) {
	device := run.device
	ack := func(id, version string) *DeviceAck {
		return &DeviceAck{LocalID: c.LocalID, LocalVersion: c.LocalVersion, ID: id, Version: version}
	}
	put := func(id string, version int64) error {
		return q.ContactSyncPut(ctx, db.ContactSyncPutParams{Device: device, ContactID: id, LocalID: c.LocalID, Version: version})
	}
	id := c.ID
	if id == "" {
		if row, err := q.ContactSyncByLocal(ctx, db.ContactSyncByLocalParams{Device: device, LocalID: c.LocalID}); err == nil {
			id = row.ContactID
		}
	}
	if id == "" {
		if c.Deleted {
			return ack("", ""), nil
		}
		in, err := clean(c.Contact)
		if err != nil {
			return ack("", ""), nil //nolint:nilerr // a contact Popcan cannot keep is acknowledged so it stops coming back
		}
		in.Favorite = false
		in.Labels = run.narrow(in.Labels, nil)
		newID, err := s.insertCounted(ctx, q, in, "", "device", device, total)
		if errors.Is(err, ErrFull) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		res.Added++
		return ack(newID, "1"), put(newID, 1)
	}
	cur, err := q.ContactGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		if c.Deleted {
			return ack("", ""), q.ContactSyncDelete(ctx, db.ContactSyncDeleteParams{Device: device, ContactID: id})
		}
		res.Kept++
		a := ack(id, c.Version)
		a.Delete = true
		return a, nil
	}
	if err != nil {
		return nil, err
	}
	known, err := q.ContactSyncGet(ctx, db.ContactSyncGetParams{Device: device, ContactID: id})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	devVer, _ := strconv.ParseInt(c.Version, 10, 64)
	conflict := devVer != cur.Version && known.Version != cur.Version
	deviceWins := !conflict || run.rule == RuleDevice || (run.rule == RuleNewest && run.dirtyAt > 0 && run.dirtyAt >= cur.UpdatedAt)
	current := strconv.FormatInt(cur.Version, 10)
	if c.Deleted {
		if !deviceWins {
			res.Kept++
			return ack(id, current), q.ContactSyncDelete(ctx, db.ContactSyncDeleteParams{Device: device, ContactID: id})
		}
		if err := q.ContactDelete(ctx, id); err != nil {
			return nil, err
		}
		*total--
		res.Removed++
		return ack("", ""), q.ContactSyncDelete(ctx, db.ContactSyncDeleteParams{Device: device, ContactID: id})
	}
	in, cerr := clean(c.Contact)
	if !deviceWins || cerr != nil {
		res.Kept++
		return ack(id, current), put(id, 0)
	}
	had := labelsOf(cur.Labels)
	if c.HasGroups {
		in.Labels = run.narrow(in.Labels, had)
	} else {
		in.Labels = had
	}
	in.Favorite = in.Favorite && cur.Favorite == 1
	in.Birthday = cur.Birthday
	if err := s.update(ctx, q, id, in); err != nil {
		return nil, err
	}
	res.Updated++
	next := cur.Version + 1
	return ack(id, strconv.FormatInt(next, 10)), put(id, next)
}

func (s *Service) SyncNow(ctx context.Context) (ContactSyncResult, error) {
	sy := s.syncer()
	if sy == nil {
		return ContactSyncResult{}, ErrUnavailable
	}
	r, err := sy.SyncNow(ctx)
	if err != nil {
		return r, ErrUnavailable
	}
	return r, nil
}

func (s *Service) PushToDevice(ctx context.Context, id, device string) error {
	sy := s.syncer()
	if sy == nil {
		return ErrUnavailable
	}
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	if err := sy.PushOne(ctx, cleanDevice(device), id); err != nil {
		return ErrUnavailable
	}
	return nil
}

func (s *Service) SyncDevices(ctx context.Context) ([]ContactSyncDevice, error) {
	sy := s.syncer()
	if sy == nil {
		return []ContactSyncDevice{}, nil
	}
	devs, err := sy.Devices(ctx)
	if err != nil {
		return nil, ErrUnavailable
	}
	states, err := s.st.Q.ContactSyncDeviceList(ctx)
	if err != nil {
		return nil, err
	}
	counts, err := s.st.Q.ContactSyncCounts(ctx)
	if err != nil {
		return nil, err
	}
	byState := map[string]db.ContactSyncDevice{}
	for _, st := range states {
		byState[st.Device] = st
	}
	byCount := map[string]int{}
	for _, c := range counts {
		byCount[c.Device] = int(c.N)
	}
	out := make([]ContactSyncDevice, 0, len(devs))
	for _, d := range devs {
		d.Enabled = true
		if st, ok := byState[d.ID]; ok {
			d.Enabled, d.SyncedAt, d.Error = st.Enabled == 1, st.SyncedAt, st.Error
		}
		d.Count = byCount[d.ID]
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b ContactSyncDevice) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
	return out, nil
}

func (s *Service) ContactDeviceApps(ctx context.Context, device string) (ContactDeviceApps, error) {
	sy := s.syncer()
	if sy == nil {
		return ContactDeviceApps{}, ErrUnavailable
	}
	r, err := sy.Apps(ctx, cleanDevice(device))
	if err != nil {
		return ContactDeviceApps{}, ErrUnavailable
	}
	return r, nil
}

func validVisibility(in ContactVisibilityInput) bool {
	switch in.Mode {
	case "all", "none":
		return len(in.Contacts) == 0 && len(in.Groups) == 0
	case "some":
		return len(in.Contacts) <= 10000 && len(in.Groups) <= 500
	}
	return false
}

func (s *Service) SetVisibility(ctx context.Context, kind, actor, device, pkg string, in ContactVisibilityInput) (ContactAppAccess, error) {
	sy := s.syncer()
	if sy == nil {
		return ContactAppAccess{}, ErrUnavailable
	}
	if !validVisibility(in) {
		return ContactAppAccess{}, ErrInvalid
	}
	device = cleanDevice(device)
	out, err := sy.SetVisibility(ctx, device, pkg, in)
	if err != nil {
		if errors.Is(err, ErrInvalid) {
			return ContactAppAccess{}, ErrInvalid
		}
		return ContactAppAccess{}, ErrUnavailable
	}
	s.Audit(ctx, kind, actor, "visibility."+in.Mode, device+" "+pkg, len(in.Contacts)+len(in.Groups))
	return out, nil
}
