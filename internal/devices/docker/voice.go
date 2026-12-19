package docker

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

const (
	VoiceNetwork   = "popcan-voice"
	VoiceContainer = "popcan-voice"
	VoiceCache     = "popcan-voice-cache"
	VoicePort      = "8000"

	labelVoice = "app.popcan.voice"

	voiceMemory = 4 << 30
	voiceCPUs   = 4_000_000_000
	voicePids   = 1024
	voiceHome   = "/home/ubuntu/.cache/huggingface/hub"
)

// Voice runs the local speech server next to Popcan: one container of a Speaches image on a network of its own,
// with a volume that keeps the models it downloads.
type Voice struct {
	p *Provider
}

func NewVoice(cfg func(context.Context) Config) *Voice {
	return &Voice{p: New(func(ctx context.Context) Config {
		c := cfg(ctx)
		c.Network, c.Uplink = VoiceNetwork, VoiceNetwork
		return c
	}, time.Now)}
}

// VoiceState is what the engine says about the speech server.
type VoiceState struct {
	Exists  bool
	Running bool
	Image   string
}

func voiceConfig(image string) containerConfig {
	cc := containerConfig{
		Image:  image,
		Env:    []string{"WHISPER__COMPUTE_TYPE=int8", "WHISPER__INFERENCE_DEVICE=cpu", "ENABLE_UI=false"},
		Labels: map[string]string{labelVoice: "server"},
	}
	hc := &cc.HostConfig
	hc.NetworkMode = VoiceNetwork
	hc.CapDrop = []string{"ALL"}
	hc.SecurityOpt = []string{"no-new-privileges"}
	hc.Tmpfs = map[string]string{"/tmp": "rw,nosuid,nodev,mode=1777,size=512m"}
	hc.PidsLimit = voicePids
	hc.Memory = voiceMemory
	hc.MemorySwap = hc.Memory
	hc.NanoCpus = voiceCPUs
	hc.Init = true
	hc.LogConfig = cappedLog()
	hc.RestartPolicy.Name = "unless-stopped"
	hc.Mounts = []mount{{Type: "volume", Source: VoiceCache, Target: voiceHome}}
	return cc
}

// Up makes sure the speech server runs on image and answers with its base address for the OpenAI-compatible API. A
// server in a container joins the network and uses the container's name; a server on the host uses its address there.
func (v *Voice) Up(ctx context.Context, image string) (string, error) {
	if image == "" || !validImageRef(image) {
		return "", devices.ErrInvalid
	}
	c, e := v.p.config(ctx)
	if err := v.p.network(ctx, e, VoiceNetwork, false); err != nil {
		return "", err
	}
	ci, err := v.p.inspect(ctx, e, VoiceContainer)
	switch {
	case err == nil && ci.Config.Labels[labelVoice] != "server":
		return "", devices.ErrExists
	case err == nil && ci.Config.Image != image:
		if err := v.p.removeContainer(ctx, e, VoiceContainer); err != nil {
			return "", err
		}
		err = devices.ErrNotFound
	}
	switch {
	case errors.Is(err, devices.ErrNotFound):
		if err := v.p.ensureImage(ctx, e, image); err != nil {
			return "", err
		}
		if err := v.p.createVolume(ctx, e, VoiceCache, map[string]string{labelVoice: "cache"}); err != nil {
			return "", err
		}
		if err := v.p.createContainer(ctx, e, VoiceContainer, voiceConfig(image)); err != nil && !errors.Is(err, devices.ErrExists) {
			return "", err
		}
	case err != nil:
		return "", err
	}
	if err := mapErr(v.p.startContainer(ctx, e, VoiceContainer)); err != nil {
		return "", err
	}
	if c.Self != "" {
		_ = v.p.joinSelf(ctx, c, e)
		return "http://" + VoiceContainer + ":" + VoicePort + "/v1", nil
	}
	if ci, err = v.p.inspect(ctx, e, VoiceContainer); err != nil {
		return "", err
	}
	a, err := netip.ParseAddr(ci.NetworkSettings.Networks[VoiceNetwork].IPAddress)
	if err != nil || !a.Unmap().IsPrivate() {
		return "", devices.ErrUnavailable
	}
	return "http://" + netip.AddrPortFrom(a.Unmap(), 8000).String() + "/v1", nil
}

func (v *Voice) State(ctx context.Context) (VoiceState, error) {
	_, e := v.p.config(ctx)
	ci, err := v.p.inspect(ctx, e, VoiceContainer)
	if errors.Is(err, devices.ErrNotFound) {
		return VoiceState{}, nil
	}
	if err != nil {
		return VoiceState{}, err
	}
	if ci.Config.Labels[labelVoice] != "server" {
		return VoiceState{}, nil
	}
	return VoiceState{Exists: true, Running: ci.State.Running, Image: ci.Config.Image}, nil
}

// Remove takes the speech server away. The downloaded models stay unless models is set.
func (v *Voice) Remove(ctx context.Context, models bool) error {
	c, e := v.p.config(ctx)
	st, err := v.State(ctx)
	if err != nil {
		return err
	}
	if st.Exists {
		if err := v.p.removeContainer(ctx, e, VoiceContainer); err != nil && !errors.Is(err, devices.ErrNotFound) {
			return err
		}
	}
	if c.Self != "" {
		_ = e.do(ctx, http.MethodPost, "/networks/"+url.PathEscape(VoiceNetwork)+"/disconnect", nil, map[string]any{"Container": c.Self, "Force": true}, nil)
	}
	if models {
		if err := v.p.removeVolume(ctx, e, VoiceCache); err != nil && !errors.Is(err, devices.ErrNotFound) {
			return err
		}
	}
	return nil
}
