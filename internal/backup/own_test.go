package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
)

const ownKeyText = "PCBK2-AAAAA"

// ownStub answers every call with err, or with next to nothing, and notes its name.
type ownStub struct {
	err   error
	calls []string
}

func (o *ownStub) did(name string, args ...any) error {
	o.calls = append(o.calls, strings.TrimSpace(name+" "+strings.TrimSpace(fmt.Sprintln(args...))))
	return o.err
}

func (o *ownStub) Status(context.Context) (OwnBackupStatus, error) {
	return OwnBackupStatus{}, o.did("status")
}

func (o *ownStub) List(_ context.Context, cursor string, limit int) (OwnBackups, error) {
	return OwnBackups{Items: []OwnBackup{}}, o.did("list", cursor, limit)
}

func (o *ownStub) Get(_ context.Context, id string) (OwnBackup, error) {
	return OwnBackup{}, o.did("get", id)
}
func (o *ownStub) Create(context.Context) (OwnBackup, error) { return OwnBackup{}, o.did("create") }
func (o *ownStub) Pin(_ context.Context, id string, on bool) (OwnBackup, error) {
	return OwnBackup{}, o.did("pin", id, on)
}

func (o *ownStub) Delete(_ context.Context, id string) (OwnBackup, error) {
	return OwnBackup{}, o.did("delete", id)
}

func (o *ownStub) Restore(_ context.Context, id, place string) (OwnRestoring, error) {
	return OwnRestoring{}, o.did("restore", id, place)
}
func (o *ownStub) CancelRestore(context.Context) error { return o.did("cancel") }
func (o *ownStub) Check(_ context.Context, place string, all bool) error {
	return o.did("check", place, all)
}
func (o *ownStub) Trial(_ context.Context, place string) error { return o.did("trial", place) }
func (o *ownStub) Plan(context.Context) (BackupPlan, error)    { return BackupPlan{}, o.did("plan") }

func (o *ownStub) SetPlan(_ context.Context, in BackupPlanChange) (BackupPlan, error) {
	return BackupPlan{}, o.did("set-plan", in.Preset)
}

func (o *ownStub) Places(context.Context) (BackupPlaces, error) {
	return BackupPlaces{}, o.did("places")
}

func (o *ownStub) LookPlace(_ context.Context, host string, port int) (BackupHost, error) {
	return BackupHost{}, o.did("look", host, port)
}

func (o *ownStub) SavePlace(_ context.Context, id string, in BackupPlaceInput) (BackupPlaceTest, error) {
	return BackupPlaceTest{}, o.did("save", id, in.Kind)
}

func (o *ownStub) TestPlace(_ context.Context, id string) (BackupPlaceTest, error) {
	return BackupPlaceTest{}, o.did("test", id)
}
func (o *ownStub) RemovePlace(_ context.Context, id string) error { return o.did("remove", id) }
func (o *ownStub) Key(context.Context) (BackupKeyFacts, error)    { return BackupKeyFacts{}, o.did("key") }

func (o *ownStub) ShowKey(context.Context) (BackupKeyText, error) {
	return BackupKeyText{ID: "k", Key: ownKeyText}, o.did("show")
}

func (o *ownStub) CheckKey(_ context.Context, typed string) (BackupKeyAnswer, error) {
	return BackupKeyAnswer{Result: "current"}, o.did("compare", typed)
}
func (o *ownStub) KeySaved(_ context.Context, id string) error { return o.did("saved", id) }
func (o *ownStub) PutKey(_ context.Context, typed string) (BackupKeyFacts, error) {
	return BackupKeyFacts{}, o.did("put", typed)
}

func (o *ownStub) ChangeKey(context.Context) (BackupKeyFacts, error) {
	return BackupKeyFacts{}, o.did("change")
}

func (o *ownStub) StartOver(context.Context, bool) (BackupKeyFacts, error) {
	return BackupKeyFacts{}, o.did("start-over")
}

const (
	byToken  = "a token"
	byOwner  = "the owner"
	byRecent = "a recent sign-in"
)

var ownRoutes = []struct{ method, path, body, call, who string }{
	{http.MethodGet, "backups-own/status", "", "status", byToken},
	{http.MethodGet, "backups-own?cursor=c&limit=5", "", "list c 5", byToken},
	{http.MethodGet, "backups-own/items/b", "", "get b", byToken},
	{http.MethodPost, "backups-own", "", "create", byToken},
	{http.MethodGet, "backups-plan", "", "plan", byToken},
	{http.MethodPut, "backups-own/items/b/pin", `{"pinned":true}`, "pin b true", byOwner},
	{http.MethodDelete, "backups-own/restore", "", "cancel", byOwner},
	{http.MethodPut, "backups-plan", `{"preset":"light","schedule":"0 18 * * *","places":["here"]}`, "set-plan light", byOwner},
	{http.MethodGet, "backups-places", "", "places", byOwner},
	{http.MethodPost, "backups-places/p/check", `{"all":true}`, "check p true", byOwner},
	{http.MethodPost, "backups-places/p/try", "", "trial p", byOwner},
	{http.MethodGet, "backups-key", "", "key", byOwner},
	{http.MethodPost, "backups-key/saved", `{"id":"k"}`, "saved k", byOwner},
	{http.MethodDelete, "backups-own/items/b", "", "delete b", byRecent},
	{http.MethodPost, "backups-own/items/b/restore", `{"place":"p"}`, "restore b p", byRecent},
	{http.MethodPost, "backups-places-look", `{"host":"nas","port":22}`, "look nas 22", byRecent},
	{http.MethodPost, "backups-places", `{"kind":"disk","name":"n","folder":"f"}`, "save disk", byRecent},
	{http.MethodPut, "backups-places/p", `{"kind":"s3","name":"n"}`, "save p s3", byRecent},
	{http.MethodDelete, "backups-places/p", "", "remove p", byRecent},
	{http.MethodPost, "backups-places/p/test", "", "test p", byRecent},
	{http.MethodPost, "backups-key/reveal", "", "show", byRecent},
	{http.MethodPost, "backups-key/compare", `{"key":"x"}`, "compare x", byRecent},
	{http.MethodPut, "backups-key", `{"key":"x"}`, "put x", byRecent},
	{http.MethodPost, "backups-key/change", "", "change", byRecent},
	{http.MethodPost, "backups-start-over", "", "start-over", byRecent},
	{http.MethodPost, "backups-places/p/accept", "", "accept p", byRecent},
	{http.MethodDelete, "backups-places-suggested", "", "dismiss", byOwner},
	{http.MethodGet, "backups-move", "", "move", byToken},
	{http.MethodPost, "backups-move", `{"backup":"b"}`, "start-move b", byRecent},
	{http.MethodDelete, "backups-move", "", "drop-move", byOwner},
}

func ownAPI(t *testing.T, own Own, si *signIns) *apitest.Env {
	t.Helper()
	e := apitest.New(t)
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	si.at = now
	RegisterOwn(e.API, own, si, func(context.Context) time.Duration { return 10 * time.Minute }, func() time.Time { return now })
	e.Start()
	e.Owner()
	return e
}

func TestWhoMayDoWhatWithPopcansBackups(t *testing.T) {
	t.Parallel()
	own, si := &ownStub{}, &signIns{}
	e := ownAPI(t, own, si)
	if n := len(e.API.API.OpenAPI().Paths); n < 15 {
		t.Fatalf("%d paths", n)
	}
	registered := 0
	for _, p := range e.API.API.OpenAPI().Paths {
		for _, o := range []any{p.Get, p.Post, p.Put, p.Delete} {
			if b, _ := json.Marshal(o); strings.Contains(string(b), `"backups-`) {
				registered++
			}
		}
	}
	// The download answers no JSON.
	if registered--; registered != len(ownRoutes) {
		t.Fatalf("%d operations and %d in this test", registered, len(ownRoutes))
	}
	session := e.Token
	_, token, err := e.Auth.CreateAPIToken(t.Context(), "agent", []string{"backups.*"})
	if err != nil {
		t.Fatal(err)
	}
	fresh := si.at
	for _, r := range ownRoutes {
		for _, as := range []struct {
			name, token string
			at          time.Time
			want        int
		}{
			{"token", token, fresh, map[string]int{byToken: 0, byOwner: http.StatusForbidden, byRecent: http.StatusForbidden}[r.who]},
			{"old sign-in", session, fresh.Add(-time.Hour), map[string]int{byRecent: http.StatusPreconditionRequired}[r.who]},
			{"owner", session, fresh, 0},
			{"nobody", "", fresh, http.StatusUnauthorized},
		} {
			own.calls, si.at, e.Token = nil, as.at, as.token
			code, body := e.Do(r.method, "/api/v1/"+r.path, r.body)
			if as.want == 0 {
				if code/100 != 2 || len(own.calls) != 1 || own.calls[0] != r.call {
					t.Errorf("%s %s as %s: %d %s %q, want %q", r.method, r.path, as.name, code, body, own.calls, r.call)
				}
			} else if code != as.want || len(own.calls) != 0 {
				t.Errorf("%s %s as %s: %d %s %q, want %d", r.method, r.path, as.name, code, body, own.calls, as.want)
			}
			if strings.Contains(body, ownKeyText) != (r.call == "show" && as.name == "owner") {
				t.Errorf("%s %s as %s shows the key: %s", r.method, r.path, as.name, body)
			}
		}
	}
}

func TestWhatPopcansBackupsRefuse(t *testing.T) {
	t.Parallel()
	own := &ownStub{}
	e := ownAPI(t, own, &signIns{})
	for _, c := range []struct {
		err  error
		code int
		says string
	}{
		{ErrBusy, http.StatusConflict, `"code":"busy"`},
		{ErrPinned, http.StatusConflict, `"code":"pinned"`},
		{ErrNotDone, http.StatusConflict, `"code":"not-done"`},
		{ErrNotBuilt, http.StatusNotImplemented, `"code":"not-built"`},
		{places.ErrNotBuilt, http.StatusNotImplemented, `"code":"not-built"`},
		{places.ErrDuplicate, http.StatusConflict, `"code":"duplicate"`},
		{places.ErrLimit, http.StatusConflict, `"code":"limit"`},
		{places.ErrFile, http.StatusConflict, `"code":"places"`},
		{ErrKey, http.StatusConflict, `"code":"key"`},
		{places.ErrNotFound, http.StatusNotFound, "not found"},
		{&places.Wrong{Field: "bucket"}, http.StatusUnprocessableEntity, `"location":"body.bucket"`},
		{errors.New("a path /x"), http.StatusInternalServerError, ""},
	} {
		own.err = c.err
		code, body := e.Do(http.MethodPost, "/api/v1/backups-places", `{"kind":"s3","name":"n"}`)
		if code != c.code || !strings.Contains(body, c.says) || strings.Contains(body, "/x") {
			t.Errorf("%v: %d %s", c.err, code, body)
		}
	}
}

func TestEveryTroubleHasItsWord(t *testing.T) {
	t.Parallel()
	for err, want := range map[error]BackupTrouble{
		&places.Trouble{Step: places.StepReach, Err: places.ErrSignIn}: TroubleSignIn,
		errors.Join(engine.ErrInterrupted, places.ErrSlow):             TroubleInterrupted,
		errors.Join(engine.ErrPlaceGone, places.ErrSlow):               TroubleSlow,
		engine.ErrHostKey: TroubleHostKey, engine.ErrBegun: TroubleBegun, engine.ErrCannotRun: TroubleEngine,
		engine.ErrNoSpace: TroubleNoSpace, errNoRoom: TroubleNoSpace, ErrOlder: TroubleOlder, ErrKeyFile: TroubleKey,
		engine.ErrSignedOut: TroubleSignedOut, engine.ErrLimited: TroubleLimited,
		places.ErrTaken: TroubleTaken, engine.ErrFailed: TroubleFailed, errors.New("x"): TroubleFailed,
	} {
		if got := TroubleOf(err); got != want {
			t.Errorf("%v: %s, want %s", err, got, want)
		}
	}
}
