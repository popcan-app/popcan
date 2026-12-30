package backup

import (
	"context"
	"net/http"
	"time"

	"github.com/popcan-app/popcan/internal/api"
)

// PartKept is how long stays what a part replaced.
const PartKept = 7 * 24 * time.Hour

// BackupPart is something in a backup that can be put back alone.
type BackupPart struct {
	Kind  string `json:"kind" enum:"app,skill,page"`
	What  string `json:"what" doc:"The package of an app of the phone, the name of a skill or the id of a page"`
	Name  string `json:"name,omitempty"`
	Bytes int64  `json:"bytes,omitempty"`
	Gone  bool   `json:"gone,omitempty" doc:"It is not here any more"`
	// Blocked and Notes are told before anything is put back.
	Blocked string   `json:"blocked,omitempty" enum:"not-installed,signer,older,phone-off,image" doc:"Why it cannot be put back now. older: the app here is older than its data. image: the phone needs a newer system"`
	Notes   []string `json:"notes" enum:"no-keys,sign-in,shared-files,draft" doc:"What to know first. no-keys: keys the app keeps in Android do not come back. sign-in: it may ask for a new sign-in or registration. shared-files: its files in the shared storage are not part of it. draft: the code comes back as a draft to approve"`
}

type BackupParts struct {
	Items []BackupPart `json:"items"`
	Looks bool         `json:"looks,omitempty" doc:"The backup is still being read; ask again"`
}

type BackupPartStart struct {
	Backup string `json:"backup" maxLength:"40"`
	Place  string `json:"place,omitempty" maxLength:"40" doc:"Where to take it from; absent for the nearest place that has it whole"`
	Kind   string `json:"kind" enum:"app,skill,page"`
	What   string `json:"what" maxLength:"255"`
}

// BackupPartWork is one part that is, or was, put back.
type BackupPartWork struct {
	ID       string        `json:"id"`
	Backup   string        `json:"backup"`
	Kind     string        `json:"kind" enum:"app,skill,page"`
	What     string        `json:"what"`
	State    string        `json:"state" enum:"looking,keeping,putting,done,undoing,undone,failed" doc:"keeping: what is here now is kept first. undone: what was here before is back. failed: what was here is back or was not touched"`
	Error    BackupTrouble `json:"error,omitempty"`
	Created  int64         `json:"created"`
	Finished int64         `json:"finished,omitempty"`
	Kept     int64         `json:"keptUntil,omitempty" doc:"Until when it can be undone"`
	Bytes    int64         `json:"keptBytes,omitempty"`
}

type BackupPartWorks struct {
	Items []BackupPartWork `json:"items" doc:"Newest first; one at most goes on"`
}

// Parts puts one app of the phone, one skill or one page back out of a backup. What it replaces is kept first.
type Parts interface {
	PartsOf(ctx context.Context, backup, place string) (BackupParts, error)
	PartWorks(ctx context.Context) (BackupPartWorks, error)
	PutPart(ctx context.Context, in BackupPartStart) (BackupPartWork, error)
	UndoPart(ctx context.Context, id string) (BackupPartWork, error)
	// DropPart deletes what was kept.
	DropPart(ctx context.Context, id string) error
}

// RegisterParts has the operations for parts of a backup.
func RegisterParts(s *api.Server, own Parts, signIns api.SignIns, window func(context.Context) time.Duration, now func() time.Time) {
	recent := func(ctx context.Context) error { return api.RecentOwner(ctx, signIns, window(ctx), now()) }
	const read, write, path = "backups.read", "backups.write", "/api/v1/backups-parts"
	route(s, op("backups-parts-of", http.MethodGet, path+"/of/{id}", "What can be put back alone out of a backup of Popcan or of the phone, and what to know first (owner session)", read), api.OwnerOnly,
		func(ctx context.Context, in *struct {
			ID    string `path:"id" maxLength:"40"`
			Place string `query:"place" maxLength:"40"`
		},
		) (*ownBody[BackupParts], error) {
			return answer(own.PartsOf(ctx, in.ID, in.Place))
		})
	route(s, op("backups-parts-list", http.MethodGet, path, "Parts that are being put back or can be undone (owner session)", read), api.OwnerOnly,
		func(ctx context.Context, _ *none) (*ownBody[BackupPartWorks], error) {
			return answer(own.PartWorks(ctx))
		})
	route(s, op("backups-parts-put", http.MethodPost, path, "Put one part of a backup back in the background; what is here now is kept for 7 days (owner session signed in recently)", write), recent,
		func(ctx context.Context, in *struct{ Body BackupPartStart }) (*ownBody[BackupPartWork], error) {
			return answer(own.PutPart(ctx, in.Body))
		})
	route(s, op("backups-parts-undo", http.MethodPost, path+"/{id}/undo", "Put back what was there before, in the background (owner session signed in recently)", write), recent,
		func(ctx context.Context, in *idIn) (*ownBody[BackupPartWork], error) {
			return answer(own.UndoPart(ctx, in.ID))
		})
	route(s, op("backups-parts-drop", http.MethodDelete, path+"/{id}", "Delete what was kept (owner session)", write), api.OwnerOnly,
		func(ctx context.Context, in *idIn) (*none, error) { return &none{}, ownErr(own.DropPart(ctx, in.ID)) })
}

func (p *Popcan) PartsOf(context.Context, string, string) (BackupParts, error) {
	return BackupParts{}, ErrNotBuilt
}

func (p *Popcan) PartWorks(context.Context) (BackupPartWorks, error) {
	return BackupPartWorks{Items: []BackupPartWork{}}, nil
}

func (p *Popcan) PutPart(context.Context, BackupPartStart) (BackupPartWork, error) {
	return BackupPartWork{}, ErrNotBuilt
}

func (p *Popcan) UndoPart(context.Context, string) (BackupPartWork, error) {
	return BackupPartWork{}, ErrNotFound
}

func (p *Popcan) DropPart(context.Context, string) error { return ErrNotFound }
