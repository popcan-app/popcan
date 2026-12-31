package contacts

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"

	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	RulePopcan = "popcan"
	RuleDevice = "device"
	RuleNewest = "newest"
)

var Rules = []string{RulePopcan, RuleDevice, RuleNewest}

type ContactSyncStatus struct {
	Available  bool   `json:"available"`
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

type ContactApps struct {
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
	PushOne(ctx context.Context, id string) error
	Phone(ctx context.Context) (ContactSyncStatus, error)
	Apps(ctx context.Context) (ContactApps, error)
	SetVisibility(ctx context.Context, pkg string, in ContactVisibilityInput) (ContactAppAccess, error)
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

type PhoneState struct {
	Enabled bool
	Listed  bool
	DirtyAt int64
}

func (s *Service) Available() bool { return s.syncer() != nil }

func (s *Service) PhoneState(ctx context.Context) (PhoneState, error) {
	if err := s.st.Q.ContactSyncDeviceEnsure(ctx, fleet.PhoneID); err != nil {
		return PhoneState{}, err
	}
	r, err := s.st.Q.ContactSyncDeviceGet(ctx, fleet.PhoneID)
	if err != nil {
		return PhoneState{}, err
	}
	return PhoneState{Enabled: r.Enabled == 1, Listed: r.Listed == 1, DirtyAt: r.DirtyAt}, nil
}

func (s *Service) MarkDirty(ctx context.Context) {
	_ = s.st.Q.ContactSyncDeviceEnsure(ctx, fleet.PhoneID)
	_ = s.st.Q.ContactSyncDeviceDirty(ctx, db.ContactSyncDeviceDirtyParams{DirtyAt: s.now().Unix(), Device: fleet.PhoneID})
}

func (s *Service) SetListed(ctx context.Context, listed bool) error {
	return s.st.Q.ContactSyncDeviceListed(ctx, db.ContactSyncDeviceListedParams{Listed: b2i(listed), Device: fleet.PhoneID})
}

func (s *Service) FinishSync(ctx context.Context, errCode string, seenDirty int64) {
	_ = s.st.Q.ContactSyncDeviceEnsure(ctx, fleet.PhoneID)
	_ = s.st.Q.ContactSyncDeviceDone(ctx, db.ContactSyncDeviceDoneParams{SyncedAt: s.now().Unix(), Error: textcap.Line(errCode, 40), Seen: seenDirty, Device: fleet.PhoneID})
}

func (s *Service) SetSyncEnabled(ctx context.Context, enabled bool) error {
	if err := s.st.Q.ContactSyncDeviceEnsure(ctx, fleet.PhoneID); err != nil {
		return err
	}
	if err := s.st.Q.ContactSyncDeviceEnable(ctx, db.ContactSyncDeviceEnableParams{Enabled: b2i(enabled), Device: fleet.PhoneID}); err != nil {
		return err
	}
	if !enabled {
		_ = s.SetListed(ctx, false)
	}
	s.changed()
	return nil
}

func (s *Service) Outgoing(ctx context.Context, limit int) ([]ContactItem, []string, error) {
	rows, err := s.st.Q.ContactSyncOutgoing(ctx, db.ContactSyncOutgoingParams{Device: fleet.PhoneID, Lim: int64(limit)})
	if err != nil {
		return nil, nil, err
	}
	items := make([]ContactItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, toItem(r))
	}
	gone, err := s.st.Q.ContactSyncGone(ctx, db.ContactSyncGoneParams{Device: fleet.PhoneID, Limit: int64(limit)})
	return items, gone, err
}

func (s *Service) RecordPushed(ctx context.Context, items []Pushed) error {
	return s.st.Tx(ctx, func(q *db.Queries) error {
		for _, p := range items {
			var err error
			if p.Deleted {
				err = q.ContactSyncDelete(ctx, db.ContactSyncDeleteParams{Device: fleet.PhoneID, ContactID: p.ID})
			} else {
				err = q.ContactSyncPut(ctx, db.ContactSyncPutParams{Device: fleet.PhoneID, ContactID: p.ID, LocalID: p.LocalID, Version: p.Version})
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) Reconcile(ctx context.Context, entries []DeviceEntry) ([]string, error) {
	var gone []string
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		gone = nil
		if err := q.ContactSyncClear(ctx, fleet.PhoneID); err != nil {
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
			if err := q.ContactSyncPut(ctx, db.ContactSyncPutParams{Device: fleet.PhoneID, ContactID: e.ID, LocalID: e.LocalID, Version: v}); err != nil {
				return err
			}
		}
		if err := q.ContactSyncDeviceEnsure(ctx, fleet.PhoneID); err != nil {
			return err
		}
		return q.ContactSyncDeviceListed(ctx, db.ContactSyncDeviceListedParams{Listed: 1, Device: fleet.PhoneID})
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

func (s *Service) SyncedCount(ctx context.Context) (int, error) {
	n, err := s.st.Q.ContactSyncCount(ctx, fleet.PhoneID)
	return int(n), err
}

type pullRun struct {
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

func (s *Service) ApplyPulled(ctx context.Context, changes []DeviceChange) ([]DeviceAck, ContactSyncResult, error) {
	run := pullRun{rule: s.conflictRule(ctx), shared: SharedLabels(s.setting(ctx, SettingLabels))}
	if st, err := s.st.Q.ContactSyncDeviceGet(ctx, fleet.PhoneID); err == nil {
		run.dirtyAt = st.DirtyAt
	}
	var acks []DeviceAck
	var res ContactSyncResult
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		acks, res = nil, ContactSyncResult{}
		full, err := s.room(ctx, q)
		if err != nil {
			return err
		}
		for _, c := range changes {
			a, err := s.applyOne(ctx, q, run, c, &res, full)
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

func (s *Service) applyOne(ctx context.Context, q *db.Queries, run pullRun, c DeviceChange, res *ContactSyncResult, full *room) (*DeviceAck, error) {
	ack := func(id, version string) *DeviceAck {
		return &DeviceAck{LocalID: c.LocalID, LocalVersion: c.LocalVersion, ID: id, Version: version}
	}
	put := func(id string, version int64) error {
		return q.ContactSyncPut(ctx, db.ContactSyncPutParams{Device: fleet.PhoneID, ContactID: id, LocalID: c.LocalID, Version: version})
	}
	id := c.ID
	if id == "" {
		if row, err := q.ContactSyncByLocal(ctx, db.ContactSyncByLocalParams{Device: fleet.PhoneID, LocalID: c.LocalID}); err == nil {
			id = row.ContactID
		}
	}
	if id == "" {
		if c.Deleted {
			return ack("", ""), nil
		}
		in, err := clean(c.Contact)
		if err != nil {
			return ack("", ""), nil //nolint:nilerr // invalid contact acked and skipped
		}
		in.Favorite = false
		in.Labels = run.narrow(in.Labels, nil)
		newID, err := s.insert(ctx, q, in, "device", fleet.PhoneID, full)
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
			return ack("", ""), q.ContactSyncDelete(ctx, db.ContactSyncDeleteParams{Device: fleet.PhoneID, ContactID: id})
		}
		res.Kept++
		a := ack(id, c.Version)
		a.Delete = true
		return a, nil
	}
	if err != nil {
		return nil, err
	}
	known, err := q.ContactSyncGet(ctx, db.ContactSyncGetParams{Device: fleet.PhoneID, ContactID: id})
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
			return ack(id, current), q.ContactSyncDelete(ctx, db.ContactSyncDeleteParams{Device: fleet.PhoneID, ContactID: id})
		}
		if err := q.ContactDelete(ctx, id); err != nil {
			return nil, err
		}
		full.contacts--
		res.Removed++
		return ack("", ""), q.ContactSyncDelete(ctx, db.ContactSyncDeleteParams{Device: fleet.PhoneID, ContactID: id})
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
	err = s.updateIn(ctx, q, cur, in, full)
	if errors.Is(err, ErrFull) {
		return nil, nil
	}
	if err != nil {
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

func (s *Service) PushToPhone(ctx context.Context, id string) error {
	sy := s.syncer()
	if sy == nil {
		return ErrUnavailable
	}
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	if err := sy.PushOne(ctx, id); err != nil {
		return ErrUnavailable
	}
	return nil
}

func (s *Service) SyncStatus(ctx context.Context) (ContactSyncStatus, error) {
	sy := s.syncer()
	if sy == nil {
		return ContactSyncStatus{}, nil
	}
	st, err := sy.Phone(ctx)
	if err != nil {
		return ContactSyncStatus{}, ErrUnavailable
	}
	st.Available = true
	st.Enabled = true
	if row, err := s.st.Q.ContactSyncDeviceGet(ctx, fleet.PhoneID); err == nil {
		st.Enabled, st.SyncedAt, st.Error = row.Enabled == 1, row.SyncedAt, row.Error
	}
	n, err := s.st.Q.ContactSyncCount(ctx, fleet.PhoneID)
	if err != nil {
		return ContactSyncStatus{}, err
	}
	st.Count = int(n)
	return st, nil
}

func (s *Service) Apps(ctx context.Context) (ContactApps, error) {
	sy := s.syncer()
	if sy == nil {
		return ContactApps{}, ErrUnavailable
	}
	r, err := sy.Apps(ctx)
	if err != nil {
		return ContactApps{}, ErrUnavailable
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

func (s *Service) SetVisibility(ctx context.Context, kind, actor, pkg string, in ContactVisibilityInput) (ContactAppAccess, error) {
	sy := s.syncer()
	if sy == nil {
		return ContactAppAccess{}, ErrUnavailable
	}
	if !validVisibility(in) {
		return ContactAppAccess{}, ErrInvalid
	}
	out, err := sy.SetVisibility(ctx, pkg, in)
	if err != nil {
		if errors.Is(err, ErrInvalid) {
			return ContactAppAccess{}, ErrInvalid
		}
		return ContactAppAccess{}, ErrUnavailable
	}
	s.Audit(ctx, kind, actor, "visibility."+in.Mode, pkg, len(in.Contacts)+len(in.Groups))
	return out, nil
}
