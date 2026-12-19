package docker

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
)

const voiceImage = "ghcr.io/speaches-ai/speaches:latest-cpu"

func TestVoiceRunsHardenedOnItsOwnNetwork(t *testing.T) {
	f, hs := startFake(t)
	v := NewVoice(func(context.Context) Config { return Config{Socket: hs.URL} })
	base, err := v.Up(t.Context(), voiceImage)
	if err != nil {
		t.Fatal(err)
	}
	c := f.containers[VoiceContainer]
	if c == nil || c.Status != "running" || base != "http://"+c.IPs[VoiceNetwork]+":8000/v1" {
		t.Fatalf("%q %+v", base, c)
	}
	if f.internal[VoiceNetwork] {
		t.Fatal("the speech server needs a route out to download its models")
	}
	hc := c.Config.HostConfig
	if hc.NetworkMode != VoiceNetwork || !slices.Equal(hc.CapDrop, []string{"ALL"}) || len(hc.CapAdd) != 0 || !slices.Equal(hc.SecurityOpt, []string{"no-new-privileges"}) ||
		hc.Memory == 0 || hc.MemorySwap != hc.Memory || hc.NanoCpus == 0 || hc.PidsLimit == 0 || len(hc.Devices) != 0 || hc.LogConfig == nil || hc.RestartPolicy.Name != "unless-stopped" {
		t.Fatalf("%+v", hc)
	}
	if len(hc.Mounts) != 1 || hc.Mounts[0].Source != VoiceCache || c.Config.Labels[labelVoice] != "server" || c.Config.Labels[labelDevice] != "" {
		t.Fatalf("%+v", c.Config)
	}
	if again, err := v.Up(t.Context(), voiceImage); err != nil || again != base || len(f.created) != 1 {
		t.Fatal("a second Up makes another container", again, err, len(f.created))
	}
	st, err := v.State(t.Context())
	if err != nil || !st.Exists || !st.Running || st.Image != voiceImage {
		t.Fatal(st, err)
	}
	if _, err := v.Up(t.Context(), voiceImage+"-new"); err != nil || len(f.created) != 2 || f.containers[VoiceContainer].Config.Image != voiceImage+"-new" {
		t.Fatal("a new image does not replace the container", err)
	}
	if _, ok := f.volumes[VoiceCache]; !ok {
		t.Fatal("the models went with the container")
	}
	if err := v.Remove(t.Context(), false); err != nil || f.containers[VoiceContainer] != nil {
		t.Fatal(err)
	}
	if _, ok := f.volumes[VoiceCache]; !ok {
		t.Fatal("Remove without models took the models")
	}
	if err := v.Remove(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.volumes[VoiceCache]; ok {
		t.Fatal("the models stay")
	}
}

func TestVoiceInAContainerUsesItsName(t *testing.T) {
	f, hs := startFake(t)
	f.containers["popcan-server"] = &fakeContainer{ID: "s", Name: "popcan-server", Status: "running", IPs: map[string]string{}}
	v := NewVoice(func(context.Context) Config { return Config{Socket: hs.URL, Self: "popcan-server"} })
	base, err := v.Up(t.Context(), voiceImage)
	if err != nil || base != "http://popcan-voice:8000/v1" {
		t.Fatal(base, err)
	}
	if f.containers["popcan-server"].IPs[VoiceNetwork] == "" {
		t.Fatal("the server did not join the speech server's network")
	}
}

func TestVoiceLeavesOtherContainersAlone(t *testing.T) {
	f, hs := startFake(t)
	f.containers[VoiceContainer] = &fakeContainer{ID: "x", Name: VoiceContainer, Status: "running", IPs: map[string]string{}, Config: containerConfig{Image: voiceImage, Labels: map[string]string{}}}
	v := NewVoice(func(context.Context) Config { return Config{Socket: hs.URL} })
	if _, err := v.Up(t.Context(), voiceImage); !errors.Is(err, devices.ErrExists) {
		t.Fatal(err)
	}
	if st, err := v.State(t.Context()); err != nil || st.Exists {
		t.Fatal(st, err)
	}
	if _, err := v.Up(t.Context(), "bad image ref"); !errors.Is(err, devices.ErrInvalid) {
		t.Fatal(err)
	}
}
