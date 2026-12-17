//go:build it

package app

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

func skillContainers(t *testing.T) []string {
	t.Helper()
	out, err := exec.Command("docker", "-H", "unix://"+os.Getenv("POPCAN_IT_DOCKER_SOCKET"), "ps", "-aq", "--filter", "label=app.popcan.runner").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(string(out))
}

func TestITSkillsInTheirContainer(t *testing.T) {
	image, sock := os.Getenv("POPCAN_IT_AGENTS_IMAGE"), os.Getenv("POPCAN_IT_DOCKER_SOCKET")
	if image == "" || sock == "" {
		t.Skip("POPCAN_IT_AGENTS_IMAGE and POPCAN_IT_DOCKER_SOCKET are not set")
	}
	foreign := skillContainers(t)
	dir := t.TempDir()
	cfg, db := config.Config{DataDir: dir, Listen: ":0"}, storetest.In(t, dir)
	build := func(opts ...Option) *App {
		a, err := Build(t.Context(), cfg, db, store.NopLogger(), opts...)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	a := build()
	for k, v := range map[string]string{"devices.provider": "fake", "docker.socket": sock, "agents.image": image} {
		if err := a.Settings.Set(t.Context(), k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}

	a = build(WithScriptContainer(""))
	t.Cleanup(func() { _ = a.Close() })
	waitSkills(t, a)
	if l, err := a.Agents.Skills.List(t.Context()); err != nil || len(l) != 2 {
		t.Fatalf("%d skills: %v", len(l), err)
	}
	src := `import { fn } from "popcan"
export const one = fn({ why: "One" }, () => 1)
export const spin = fn({ why: "Spin" }, () => { for (;;) {} })`
	if _, err := a.Agents.Skills.Save(t.Context(), "demo", scripthost.Files{"index.ts": src}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	owner := skills.Caller{Kind: "owner"}
	ended := make(chan error, 1)
	go func() {
		_, err := a.Agents.Skills.Call(t.Context(), owner, "demo#spin", nil, skills.Hooks{})
		ended <- err
	}()
	time.Sleep(time.Second)
	mine := skillContainers(t)
	if len(mine) != len(foreign)+1 {
		t.Fatalf("%d containers, %d before", len(mine), len(foreign))
	}
	for _, id := range mine {
		if !strings.Contains(strings.Join(foreign, " "), id) {
			if err := exec.Command("docker", "-H", "unix://"+sock, "kill", id).Run(); err != nil {
				t.Fatal(err)
			}
		}
	}
	select {
	case err := <-ended:
		if !errors.Is(err, scripthost.ErrUnavailable) {
			t.Errorf("a run whose container died: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a run outlives its container")
	}
	if out, err := a.Agents.Skills.Call(t.Context(), owner, "demo#one", nil, skills.Hooks{}); err != nil || string(out) != "1" {
		t.Errorf("after the container died: %s %v", out, err)
	}
	if err := a.Close(); err != nil {
		t.Error(err)
	}
	if left := skillContainers(t); len(left) != len(foreign) {
		t.Errorf("%d containers after the end, %d before", len(left), len(foreign))
	}
}
