package serverapps_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store/db"
)

var partCalls = []struct {
	method, path, body string
	token, recent      bool
}{
	{http.MethodGet, "/copies", "", true, false},
	{http.MethodPost, "/copies", "", true, false},
	{http.MethodPut, "/copies/plan", `{"preset":"light","places":[]}`, false, false},
	{http.MethodDelete, "/copies/c1", "", false, true},
	{http.MethodPost, "/restore", `{"copy":"c1"}`, false, true},
	{http.MethodGet, "/versions", "", true, false},
	{http.MethodPost, "/versions/look", "", true, false},
	{http.MethodPost, "/update", `{"plan":"` + strings.Repeat("a", 64) + `"}`, false, false},
	{http.MethodPut, "/versions/alone", `{"alone":true}`, false, false},
	{http.MethodPost, "/update/ask", `{"plan":"` + strings.Repeat("a", 64) + `"}`, true, false},
	{http.MethodGet, "/targets", "", false, false},
	{http.MethodPost, "/move", `{"machine":"attic"}`, false, false},
	{http.MethodPost, "/back", "", false, true},
	{http.MethodDelete, "/before/attic", "", false, true},
	{http.MethodPost, "/arrange", `{"anew":true}`, false, false},
	{http.MethodGet, "/put-away", "", false, false},
	{http.MethodPost, "/put-away", `{"days":0}`, false, false},
}

func (f *fakeService) Arrange(context.Context, string, serverapps.ServerAppArrange, serverapps.By) (serverapps.ServerJob, error) {
	return serverapps.ServerJob{}, serverapps.ErrNotBuilt
}

func (f *fakeService) Copies(context.Context, string) (serverapps.ServerAppCopies, error) {
	return serverapps.ServerAppCopies{}, serverapps.ErrNotBuilt
}

func (f *fakeService) SetCopyPlan(context.Context, string, serverapps.ServerAppCopyPlan) (serverapps.ServerAppCopies, error) {
	return serverapps.ServerAppCopies{}, serverapps.ErrNotBuilt
}

func (f *fakeService) Copy(context.Context, string, serverapps.By) (serverapps.ServerJob, error) {
	return serverapps.ServerJob{}, serverapps.ErrNotBuilt
}

func (f *fakeService) DeleteCopy(context.Context, string, string) error {
	return serverapps.ErrNotBuilt
}

func (f *fakeService) Restore(context.Context, string, serverapps.ServerAppRestore, serverapps.By) (serverapps.ServerJob, error) {
	return serverapps.ServerJob{}, serverapps.ErrNotBuilt
}

func (f *fakeService) Versions(context.Context, string) (serverapps.ServerAppVersions, error) {
	return serverapps.ServerAppVersions{}, serverapps.ErrNotBuilt
}

func (f *fakeService) LookForVersions(context.Context, string, serverapps.By) (serverapps.ServerAppVersions, error) {
	return serverapps.ServerAppVersions{}, serverapps.ErrNotBuilt
}

func (f *fakeService) UpdateAlone(context.Context, string, bool, serverapps.By) (serverapps.ServerAppVersions, error) {
	return serverapps.ServerAppVersions{}, serverapps.ErrNotBuilt
}

func (f *fakeService) AskUpdate(context.Context, string, string, serverapps.By) (serverapps.ServerAppVersions, error) {
	return serverapps.ServerAppVersions{}, serverapps.ErrNotBuilt
}

func (f *fakeService) Update(context.Context, string, serverapps.ServerAppUpdate, serverapps.By) (serverapps.ServerJob, error) {
	return serverapps.ServerJob{}, serverapps.ErrNotBuilt
}

func (f *fakeService) Targets(context.Context, string) ([]serverapps.ServerAppTarget, error) {
	return nil, serverapps.ErrNotBuilt
}

func (f *fakeService) Move(context.Context, string, serverapps.ServerAppMove, serverapps.By) (serverapps.ServerJob, error) {
	return serverapps.ServerJob{}, serverapps.ErrNotBuilt
}

func (f *fakeService) GoBack(context.Context, string, serverapps.By) (serverapps.ServerJob, error) {
	return serverapps.ServerJob{}, serverapps.ErrNotBuilt
}

func (f *fakeService) DropBefore(context.Context, string, string, serverapps.By) error {
	return serverapps.ErrNotBuilt
}

func TestAKindThatIsNotBuiltEndsAndLeavesTheAppAlone(t *testing.T) {
	t.Parallel()
	for _, list := range []map[serverapps.JobKind]func(*rig) (serverapps.ServerJob, error){copiesNotBuilt, updatesNotBuilt} {
		for kind, begin := range list {
			r := started(t)
			r.installed(version("1"))
			was := r.row()
			j := did[serverapps.ServerJob](t)(begin(r))
			if j = r.ended(j.ID); j.Kind != kind || j.Status != serverapps.JobFailed || j.Code != serverapps.CodeNotBuilt {
				t.Errorf("%s: %+v", kind, j)
			}
			if r.row() != was {
				t.Errorf("%s changed the app: %+v", kind, r.row())
			}
		}
	}
}

func TestAnAgentTakesNoWayBackAndMovesNothing(t *testing.T) {
	t.Parallel()
	r := started(t)
	r.installed(version("1"))
	ctx, was := t.Context(), r.row()
	if _, err := r.m.GoBack(ctx, app, owner); !errors.Is(err, serverapps.ErrState) {
		t.Fatalf("a way back that is not there: %v", err)
	}
	if err := r.st.Q.WayBackPut(ctx, db.WayBackPutParams{Job: "sjob_u", Thing: "app:" + app, Kind: serverapps.WayUpdate, Placement: 1, Plan: was.Plan, LeftAt: r.clock().Unix(), DeleteAt: r.clock().Add(serverapps.KeepsBack).Unix()}); err != nil {
		t.Fatal(err)
	}
	d := r.get()
	if d.Back == nil || d.Back.Kind != serverapps.WayUpdate || !d.Back.Loses {
		t.Errorf("%+v", d.Back)
	}
	for name, err := range map[string]error{
		"restore": second(r.m.Restore(ctx, app, serverapps.ServerAppRestore{Copy: "c1"}, agent)),
		"move":    second(r.m.Move(ctx, app, serverapps.ServerAppMove{Machine: "attic"}, agent)),
		"back":    second(r.m.GoBack(ctx, app, agent)),
		"yes":     second(r.m.Update(ctx, app, serverapps.ServerAppUpdate{Plan: was.Plan, Yes: true}, agent)),
	} {
		if !errors.Is(err, serverapps.ErrYes) {
			t.Errorf("an agent may %s: %v", name, err)
		}
	}
	if _, err := r.m.Move(ctx, app, serverapps.ServerAppMove{Machine: "attic"}, owner); !errors.Is(err, serverapps.ErrFit) {
		t.Errorf("a machine that is not there: %v", err)
	}
}

func second[T any](_ T, err error) error { return err }
