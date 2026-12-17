package app

import (
	"context"
	"encoding/base64"
	"errors"
	"image"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/images"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/work"
)

func pictureOf(t *testing.T, res *sdk.CallToolResult) image.Image {
	t.Helper()
	pics, _ := res.Meta[toolbox.CardImages].(map[string]any)
	url, _ := pics[toolbox.RunPicture].(string)
	if url == "" {
		return nil
	}
	_, data, _ := strings.Cut(url, ";base64,")
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil || len(raw) > 45<<10 {
		t.Fatal(len(raw), err)
	}
	pic, _, err := images.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return pic
}

// The app shows the password Popcan just typed while the run still goes on and its card is open.
func TestARunCardNeverShowsATypedSecret(t *testing.T) {
	e := newSignInEnv(t)
	ctx := t.Context()
	id, token, err := e.a.Auth.CreateAPIToken(ctx, "Claude", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	_, other, _ := e.a.Auth.CreateAPIToken(ctx, "Other", []string{"*"})
	if _, err := e.a.Agents.Skills.Save(ctx, "com-example-shop", scripthost.Files{"index.ts": canarySkill}, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	e.approve("com-example-shop")
	tk, err := e.a.Surfaces.SignIn.Request(ctx, skillSignIns{e.a}.caller(skillCaller("com-example-shop")), signin.Request{App: shopApp, Fields: []string{"password"}, Reason: "To look"})
	if err != nil {
		t.Fatal(err)
	}
	e.answer(tk.ID, signin.Answer{Values: map[string]string{"password": typedOne}})
	if tk, err = e.a.Surfaces.SignIn.Get(ctx, tk.ID); err != nil {
		t.Fatal(err)
	}

	e.echo(typedOne)
	gate, typed := make(chan struct{}), make(chan struct{})
	act := e.dev.Handler("ui.act")
	e.dev.Handle("ui.act", func(c *deviceapitest.Call) (any, error) {
		out, err := act(c)
		close(typed)
		<-gate
		return out, err
	})
	done := make(chan string, 1)
	caller := e.mcp(token)
	go func() {
		_, ran := e.call(caller, "skills_call", map[string]any{"ref": "com-example-shop#look", "params": map[string]any{"ref": tk.Reference}})
		text, _ := ran["text"].(string)
		done <- text
	}()
	select {
	case <-typed:
	case text := <-done:
		t.Fatal("the run ended before it typed", text)
	case <-time.After(30 * time.Second):
		t.Fatal("nothing was typed")
	}
	defer e.tellModel(typedOne)(4)
	running, _ := e.a.Agents.Runs.Active()
	if len(running) != 1 || running[0].CallerID != id {
		t.Fatalf("%+v", running)
	}
	run := map[string]any{"run": running[0].ID}

	s := e.mcp(token)
	res, card := e.call(s, toolbox.RunCard, run)
	if res.IsError || card["status"] != runs.StatusRunning || card["canStop"] != true {
		t.Fatalf("%+v", card)
	}
	pic := pictureOf(t, res)
	if pic == nil {
		t.Fatal("no picture, so this proves nothing")
	}
	d := e.dev.State().Displays[0]
	for _, p := range []image.Point{{X: 540, Y: 460}, {X: 540, Y: 950}} {
		r, g, b, _ := pic.At(p.X*pic.Bounds().Dx()/d.Width, p.Y*pic.Bounds().Dy()/d.Height).RGBA()
		if r+g+b > 0x3000 {
			t.Errorf("the card shows what is at %v", p)
		}
	}
	if res, _ := e.call(e.mcp(other), toolbox.RunCard, run); !res.IsError {
		t.Fatal("another token reads the run")
	}
	if res, _ := e.call(e.mcp(other), "runs_stop", run); !res.IsError {
		t.Fatal("another token stopped the run")
	}
	_, narrow, _ := e.a.Auth.CreateAPIToken(ctx, "Reader", []string{"mcp.use", "devices.read"})
	if _, err := e.mcp(narrow).CallTool(ctx, &sdk.CallToolParams{Name: toolbox.RunCard, Arguments: run}); err == nil {
		t.Fatal("a token without skills.run reads runs")
	}
	if err := e.a.Settings.Set(ctx, "privacy.screenText", "none"); err != nil {
		t.Fatal(err)
	}
	if res, _ := e.call(s, toolbox.RunCard, run); pictureOf(t, res) != nil {
		t.Fatal("the card shows a screen the owner hides from agents")
	}
	_ = e.a.Settings.Set(ctx, "privacy.screenText", "all")
	close(gate)
	if text := <-done; !strings.Contains(text, `"status":"done"`) {
		t.Fatal(text)
	}
	if res, card := e.call(s, toolbox.RunCard, run); card["status"] != "done" || card["canStop"] != false || pictureOf(t, res) == nil {
		t.Fatalf("a finished run lost its last picture: %+v", card)
	}
	traces := e.get(e.owner, "/api/v1/traces/"+running[0].Work)
	if strings.Contains(traces, `"op":"screenshot"`) {
		t.Fatal("watching a run is written to its trace")
	}
	for _, c := range e.leaks(typedOne) {
		t.Errorf("the value is in %s", c)
	}
}

func TestARunsScreenIsOnlyItsOwn(t *testing.T) {
	m, _ := fleetDevice(t)
	sm := slots.NewManager(nil, time.Now)
	ws := work.New(work.Options{Slots: sm})
	ad := agentDevices{m: m, slots: sm, works: ws, wait: 20 * time.Millisecond}
	ctx := context.Background()
	mine, _ := ws.Begin(work.KindRun, "token:a", "run", 0)
	if _, err := ad.runScreen(ctx, mine.ID, 0); !errors.Is(err, agenttools.ErrLease) {
		t.Fatal("a work without the display", err)
	}
	if err := ws.Acquire(ctx, mine, work.Need{DisplaySet: true}, time.Second); err != nil {
		t.Fatal(err)
	}
	if img, err := ad.runScreen(ctx, mine.ID, 0); err != nil || len(img.Data) == 0 {
		t.Fatal(err)
	}
	if _, err := ad.runScreen(ctx, mine.ID, 3); !errors.Is(err, agenttools.ErrLease) {
		t.Fatal("another display", err)
	}
	ws.End(mine)
	next, _ := ws.Begin(work.KindRun, "token:b", "run", 0)
	if err := ws.Acquire(ctx, next, work.Need{DisplaySet: true}, time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := ad.runScreen(ctx, mine.ID, 0); !errors.Is(err, agenttools.ErrLease) {
		t.Fatal("the screen of the next run", err)
	}
}
