package serverapps

import (
	"context"
	"slices"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

type UpdateKind string

const (
	// UpdateSame is a new image under the same tag.
	UpdateSame UpdateKind = "same"
	// UpdateSmall and UpdateBig are another tag. The first number of a big one is another.
	UpdateSmall UpdateKind = "small"
	UpdateBig   UpdateKind = "big"
)

// ServerAppVersion is what is newer than the image of a service. Without Kind nothing is, or Code says why it is not known.
type ServerAppVersion struct {
	Service string     `json:"service"`
	Image   string     `json:"image" doc:"The one that runs, as name:tag"`
	Tag     string     `json:"tag" doc:"The newer tag, the same for a new image under it; empty when there is nothing newer"`
	Digest  string     `json:"digest"`
	Kind    UpdateKind `json:"kind,omitempty" enum:"same,small,big"`
	Code    string     `json:"code,omitempty" doc:"Why it is not known: away or refused is the registry"`
	Looked  int64      `json:"looked"`
}

type ServerAppVersions struct {
	Versions []ServerAppVersion `json:"versions"`
	// Draft is the plan with all of them. It is no draft of the app until the update begins.
	Plan *ServerAppPlan `json:"plan,omitempty" doc:"The plan with everything that is newer; absent when nothing is"`
}

type ServerAppUpdate struct {
	Plan string `json:"plan" minLength:"64" maxLength:"64" doc:"The hash of the plan that was looked at"`
	Yes  bool   `json:"yes,omitempty" doc:"The owner agrees to what the plan changes; only from the owner"`
}

// UpdateService is the part of Service for new versions. The file update.go has all of it.
type UpdateService interface {
	// Versions answers what the last look found and asks no registry.
	Versions(ctx context.Context, app string) (ServerAppVersions, error)
	LookForVersions(ctx context.Context, app string) (ServerAppVersions, error)
	Update(ctx context.Context, app string, in ServerAppUpdate, by By) (ServerJob, error)
}

// Tags lists the tags of an image. It fetches no image.
type Tags interface {
	Tags(ctx context.Context, i spec.Image) ([]string, error)
}

// updateData is what an Update keeps beside jobData.Plan, Old and Copy.
type updateData struct {
	// Stopped is when the old version was stopped: what was written before is in the copy.
	Stopped int64 `json:"stopped,omitempty"`
}

// newer says whether the last look found something newer than what runs.
func (m *Manager) newer(ctx context.Context, r record) (bool, error) {
	if r.runs == nil {
		return false, nil
	}
	rows, err := m.o.Store.Q.ServerAppVersions(ctx, r.ID)
	return slices.ContainsFunc(rows, func(v db.ServerAppVersion) bool { return v.Tag != "" }), err
}

func (m *Manager) Versions(ctx context.Context, app string) (ServerAppVersions, error) {
	if _, err := m.find(ctx, app); err != nil {
		return ServerAppVersions{}, err
	}
	return ServerAppVersions{}, ErrNotBuilt
}

func (m *Manager) LookForVersions(ctx context.Context, app string) (ServerAppVersions, error) {
	return m.Versions(ctx, app)
}

func (m *Manager) Update(ctx context.Context, app string, in ServerAppUpdate, by By) (ServerJob, error) {
	if !by.Owner && in.Yes {
		return ServerJob{}, ErrYes
	}
	return m.orderPart(ctx, app, Update, by, func(_ *db.Queries, _ db.ServerApp, d *jobData) error {
		d.Plan, d.Copy, d.Update = in.Plan, &copyData{}, &updateData{}
		return nil
	}, Running, Failing)
}

// downgrade goes back from an update, on the way that r says.
func (m *Manager) downgrade(ctx context.Context, app string, r db.WaysBack, by By) (ServerJob, error) {
	return m.orderPart(ctx, app, Downgrade, by, func(_ *db.Queries, _ db.ServerApp, d *jobData) error {
		d.Plan, d.Copy, d.Way = r.Plan, &copyData{ID: r.Copy}, r.Job
		return nil
	}, Running, Starting, Failing, Stopped)
}

func updatePart() part    { return part{heavy: true, perform: notBuilt} }
func downgradePart() part { return part{heavy: true, perform: notBuilt} }
