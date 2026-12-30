package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/speech/local"
)

const voiceImage = "ghcr.io/popcan-app/voice@sha256:7f9d5f176d8468912421fa1a8a7f75bbbf04c3284ecb1caeb71739ba5fbbb69e"

func voiceBench(t *testing.T) (*fakeEngine, *Voice, local.Run) {
	t.Helper()
	f, hs := startFake(t)
	v := NewVoice("x1", func(context.Context) Config { return Config{Socket: hs.URL} })
	return f, v, local.Run{Image: voiceImage, Models: t.TempDir(), Sockets: t.TempDir()}
}

func TestVoiceHasNoNetworkAndNoRights(t *testing.T) {
	f, v, r := voiceBench(t)
	if at, err := v.Image(t.Context(), voiceImage); err != nil || at.Here {
		t.Fatal(at, err)
	}
	if err := v.Start(t.Context(), "", r); err == nil {
		t.Fatal("an image that is not here was started")
	}
	if err := v.Fetch(t.Context(), voiceImage, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	if at, err := v.Image(t.Context(), voiceImage); err != nil || !at.Here {
		t.Fatal(at, err)
	}
	if err := v.Start(t.Context(), "", r); err != nil {
		t.Fatal(err)
	}
	c := f.containers["popcan-voice-x1"]
	if c == nil || c.Status != "running" {
		t.Fatalf("%+v", c)
	}
	hc := c.Config.HostConfig
	if hc.NetworkMode != "none" || !hc.ReadonlyRootfs || !slices.Equal(hc.CapDrop, []string{"ALL"}) || len(hc.CapAdd) != 0 || !slices.Equal(hc.SecurityOpt, []string{"no-new-privileges"}) ||
		hc.Memory != voiceMemory || hc.MemorySwap != hc.Memory || hc.NanoCpus < 1e9 || hc.PidsLimit != voicePids || len(hc.Devices) != 0 || hc.LogConfig == nil || hc.RestartPolicy.Name != "no" {
		t.Fatalf("%+v", hc)
	}
	if len(c.Config.Env) != 0 || c.Config.User == "" || strings.HasPrefix(c.Config.User, "0:") {
		t.Fatalf("%q %v", c.Config.User, c.Config.Env)
	}
	if len(hc.Mounts) != 2 || hc.Mounts[0].Source != r.Sockets || hc.Mounts[1].Source != r.Models || !hc.Mounts[1].ReadOnly {
		t.Fatalf("%+v", hc.Mounts)
	}
	made := len(f.created)
	c.Status = "exited"
	if err := v.Start(t.Context(), "", r); err != nil || len(f.created) != made || c.Status != "running" {
		t.Fatal("one that rested was made anew", err)
	}
	r.Models = t.TempDir()
	if err := v.Start(t.Context(), "", r); err != nil || len(f.created) != made+1 {
		t.Fatal("other models did not make another container", err)
	}
	if err := v.Start(t.Context(), local.TrialRole, r); err != nil || f.containers["popcan-voice-x1-trial"] == nil || f.containers["popcan-voice-x1"] == nil {
		t.Fatal("a trial does not run beside the one in use", err)
	}
	for _, role := range []string{"", local.TrialRole, local.TrialRole} {
		if err := v.Stop(t.Context(), role); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.containers) != 0 {
		t.Fatal(f.containers)
	}
}

func TestAVoiceBuiltHereIsNeverDownloaded(t *testing.T) {
	f, v, _ := voiceBench(t)
	if err := v.Fetch(t.Context(), "localhost/voice:own", nil); !errors.Is(err, devices.ErrDownload) {
		t.Fatal(err)
	}
	if slices.Contains(f.requests, "POST /images/create") {
		t.Fatal(f.requests)
	}
}

func TestVoiceLeavesOtherContainersAlone(t *testing.T) {
	f, v, r := voiceBench(t)
	f.images[voiceImage] = true
	f.containers["popcan-voice-x1"] = &fakeContainer{ID: "x", Name: "popcan-voice-x1", Status: "running", IPs: map[string]string{}, Config: containerConfig{Image: voiceImage, Labels: map[string]string{}}}
	if err := v.Start(t.Context(), "", r); !errors.Is(err, devices.ErrExists) {
		t.Fatal(err)
	}
	if err := v.Stop(t.Context(), ""); !errors.Is(err, devices.ErrExists) || f.containers["popcan-voice-x1"] == nil {
		t.Fatal(err)
	}
	r.Image = "bad image ref"
	if err := v.Start(t.Context(), "", r); !errors.Is(err, devices.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestTheListIsReadOutOfTheImage(t *testing.T) {
	f, v, _ := voiceBench(t)
	f.images[voiceImage] = true
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	if err := errors.Join(tw.WriteHeader(&tar.Header{Name: "languages.json", Typeflag: tar.TypeReg, Mode: 0o644, Size: 2})); err != nil {
		t.Fatal(err)
	}
	_, _ = tw.Write([]byte("{}"))
	_ = tw.Close()
	f.carried = map[string][]byte{voiceList: b.Bytes()}
	got, err := v.List(t.Context(), voiceImage)
	if err != nil || string(got) != "{}" {
		t.Fatalf("%q %v", got, err)
	}
	f.carried = map[string][]byte{voiceList: []byte("no tar")}
	if _, err := v.List(t.Context(), voiceImage); !errors.Is(err, devices.ErrInvalid) {
		t.Fatal(err)
	}
	if len(f.containers) != 0 || slices.ContainsFunc(f.requests, func(r string) bool { return strings.HasSuffix(r, "/start") }) {
		t.Fatal("reading the list started or left a container", f.requests)
	}
}
