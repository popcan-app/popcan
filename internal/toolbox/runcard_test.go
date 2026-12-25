package toolbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
)

type runCardData struct {
	Run, Ref, Status, Result, Error string
	Cut, CanStop                    bool
	Earlier                         int
	Steps                           []runs.RunStep
	Requests                        []struct{ ID string }
	ReadAt                          int64
}

func runCard(t *testing.T, res toolbox.Result) runCardData {
	t.Helper()
	var out struct{ Card runCardData }
	if res.Card == nil || res.Card.Name != "run" || json.Unmarshal(res.Card.Data, &out) != nil {
		t.Fatalf("%+v", res.Card)
	}
	return out.Card
}

func picture(t *testing.T, res toolbox.Result) string {
	t.Helper()
	pics, _ := res.Card.Private(t.Context())[toolbox.CardImages].(map[string]string)
	return pics[toolbox.RunPicture]
}

type cardRuns struct {
	box     *toolbox.Box
	runs    *slowRuns
	mask    *signin.Mask
	hide    bool
	shots   int
	shotErr error
}

func cardRunSetup(t *testing.T) *cardRuns {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clock := func() time.Time { return time.Unix(1000, 0) }
	e := &cardRuns{mask: signin.NewMask(time.Now), runs: &slowRuns{done: make(chan struct{}), run: runs.SkillRun{
		ID: "run_1", Ref: "iki#sync", Work: "wk_1", Status: runs.StatusRunning, StartedAt: time.Now().Unix() - 30, CallerKind: author.Kind, CallerID: author.ID,
	}}}
	raw := noise(t, 900, 255)
	e.box, err = toolbox.Default(toolbox.Deps{
		Skills: skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{}, clock), Runs: e.runs, Wait: 20 * time.Millisecond, Mask: e.mask,
		ScreenText: func(context.Context) bool { return !e.hide },
		RunScreen: func(_ context.Context, work string, _ int) (agenttools.Image, error) {
			e.shots++
			if work != "wk_1" {
				t.Error("a picture of", work)
			}
			return agenttools.Image{Format: "png", Data: raw}, e.shotErr
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *cardRuns) call(t *testing.T, c toolbox.Caller, tool string) toolbox.Result {
	t.Helper()
	res, err := e.box.Call(t.Context(), c, tool, json.RawMessage(`{"run":"run_1"}`))
	if err != nil {
		t.Fatal(tool, err)
	}
	return res
}

func watcher(scope ...string) toolbox.Caller {
	return toolbox.Caller{Kind: author.Kind, ID: author.ID, Can: scopes(append(scope, "skills.run")...)}
}

func TestRunCardFollowsTheRun(t *testing.T) {
	t.Parallel()
	e := cardRunSetup(t)
	for i := range 40 {
		e.runs.step("step " + strconv.Itoa(i))
	}
	c := watcher("devices.read")
	res, err := e.box.Call(t.Context(), c, "runs_wait", json.RawMessage(`{"run":"run_1","timeoutMs":10}`))
	if err != nil {
		t.Fatal(err)
	}
	got := runCard(t, res)
	if got.Status != "running" || !got.CanStop || len(got.Steps) != 30 || got.Earlier != 10 || got.Steps[29].Label != "step 39" || time.Now().Unix()-got.ReadAt > 60 {
		t.Fatalf("%+v", got)
	}
	var both map[string]any
	if json.Unmarshal(res.Card.Data, &both) != nil || both["seq"] == nil || both["next"] == nil {
		t.Fatal("a client that gives its model only the data loses the answer", string(res.Card.Data))
	}
	if pic := picture(t, res); !strings.HasPrefix(pic, "data:image/jpeg;base64,") || len(pic) > 64<<10 {
		t.Fatal(len(pic))
	}
	picture(t, e.call(t, c, toolbox.RunCard))
	if e.shots != 1 {
		t.Fatal("two cards asked the phone", e.shots, "times within a moment")
	}

	e.runs.finish()
	done := e.call(t, c, toolbox.RunCard)
	if got := runCard(t, done); got.Status != "done" || got.CanStop || got.Result != `{"receipts":3}` || picture(t, done) == "" || e.shots != 1 {
		t.Fatalf("%+v after %d shots", got, e.shots)
	}
}

func TestRunCardKeepsToTheCallersRights(t *testing.T) {
	t.Parallel()
	e := cardRunSetup(t)
	stranger := toolbox.Caller{Kind: "token", ID: "other", Can: scopes("skills.run", "devices.read")}
	for _, tool := range []string{toolbox.RunCard, "runs_stop"} {
		if _, err := e.box.Call(t.Context(), stranger, tool, json.RawMessage(`{"run":"run_1"}`)); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("%s by a stranger: %v", tool, err)
		}
		if _, err := e.box.Call(t.Context(), toolbox.Caller{Kind: author.Kind, ID: author.ID, Can: scopes("devices.read")}, tool, json.RawMessage(`{"run":"run_1"}`)); !errors.Is(err, toolbox.ErrDenied) {
			t.Errorf("%s without skills.run: %v", tool, err)
		}
	}
	if picture(t, e.call(t, watcher(), toolbox.RunCard)) != "" || e.shots != 0 {
		t.Fatal("a picture without devices.read")
	}
	c := watcher("devices.read")
	if picture(t, e.call(t, c, toolbox.RunCard)) == "" {
		t.Fatal("no picture")
	}
	e.hide = true
	if picture(t, e.call(t, c, toolbox.RunCard)) != "" {
		t.Fatal("the last picture outlives the owner's word")
	}
	e.hide = false
	if got := runCard(t, e.call(t, c, "runs_stop")); got.Status != "cancelled" || got.CanStop {
		t.Fatalf("%+v", got)
	}
}

func TestRunCardDropsAnUnsafePicture(t *testing.T) {
	t.Parallel()
	e := cardRunSetup(t)
	c := watcher("devices.read")
	if picture(t, e.call(t, c, toolbox.RunCard)) == "" {
		t.Fatal("no picture")
	}
	time.Sleep(2100 * time.Millisecond)
	e.shotErr = agenttools.ErrRejected
	if picture(t, e.call(t, c, toolbox.RunCard)) != "" {
		t.Fatal("the picture before a refused one is still shown")
	}
	e.runs.finish()
	if picture(t, e.call(t, c, toolbox.RunCard)) != "" {
		t.Fatal("a finished run brings the picture back")
	}
}

func TestRunCardHidesTypedSecrets(t *testing.T) {
	t.Parallel()
	const secret = "hunter2-correct-horse"
	e := cardRunSetup(t)
	e.mask.Add(secret, time.Now().Add(time.Hour))
	e.runs.step("typed " + secret)
	e.runs.mu.Lock()
	e.runs.run.Error = strings.Repeat("x", 2<<10-9) + secret
	e.runs.run.Result = json.RawMessage(`{"note":"` + strings.Repeat("y", 4<<10-19) + secret + `"}`)
	e.runs.mu.Unlock()
	res := e.call(t, watcher(), toolbox.RunCard)
	for _, text := range []string{res.Text, string(res.Card.Data)} {
		if strings.Contains(text, secret[:8]) || !strings.Contains(text, signin.Hidden) {
			t.Fatal(text)
		}
	}
}
