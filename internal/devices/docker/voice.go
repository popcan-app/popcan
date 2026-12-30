package docker

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path"
	"runtime"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/speech/local"
)

const (
	labelVoice       = "app.popcan.voice"
	labelVoiceModels = labelVoice + ".models"

	voiceUser    = 65532
	voiceMemory  = 1200 << 20
	voicePids    = 128
	voiceCores   = 4
	voiceSockets = "/run/voice"
	voiceModels  = "/models"
	voiceList    = "/opt/voice/share/voice/languages.json"
	voiceStop    = 30 * time.Second
)

// Voice runs the program of local speech: a container without a network and without rights that sees the models and the
// folder of its two sockets. It ends by itself when nobody needs it.
type Voice struct {
	p     *Provider
	owner string
}

// NewVoice takes the name of this server for good, as NewRunners does.
func NewVoice(owner string, cfg func(context.Context) Config) *Voice {
	return &Voice{p: New(cfg, time.Now), owner: owner}
}

func (v *Voice) name(role string) string { return "popcan-voice-" + v.owner + role }

func (v *Voice) config(image, models string) containerConfig {
	cc := confined(image, "none", map[string]string{labelVoice: v.owner, labelVoiceModels: path.Base(models)})
	hc := &cc.HostConfig
	hc.Memory, hc.MemorySwap, hc.PidsLimit = voiceMemory, voiceMemory, voicePids
	hc.NanoCpus = int64(min(voiceCores, runtime.NumCPU())) * 1_000_000_000
	hc.LogConfig = cappedLog()
	return cc
}

func (v *Voice) Image(ctx context.Context, ref string) (local.Program, error) {
	if !validImageRef(ref) {
		return local.Program{}, devices.ErrInvalid
	}
	_, e := v.p.config(ctx)
	var img struct {
		Size int64 `json:"Size"`
	}
	err := e.do(ctx, http.MethodGet, "/images/"+ref+"/json", nil, nil, &img)
	if errors.Is(err, errMissing) {
		return local.Program{}, nil
	}
	return local.Program{Here: err == nil, Bytes: img.Size}, mapErr(err)
}

// Fetch downloads an image. One named localhost/ was built here and is never downloaded.
func (v *Voice) Fetch(ctx context.Context, ref string, said func(done, total int64)) error {
	at, err := v.Image(ctx, ref)
	if err != nil {
		return err
	}
	_, e := v.p.config(ctx)
	if at.Here {
		return v.p.ensureImage(ctx, e, ref)
	}
	if strings.HasPrefix(ref, "localhost/") {
		return devices.ErrDownload
	}
	return v.p.pull(ctx, e, ref, func(f devices.Fetched) { said(f.Bytes, f.Total) })
}

// List reads the list of languages out of an image without starting it.
func (v *Voice) List(ctx context.Context, ref string) ([]byte, error) {
	_, e := v.p.config(ctx)
	name := randomID("popcan-voice-list-")
	if err := v.p.createContainer(ctx, e, name, confined(ref, "none", map[string]string{labelVoice: v.owner})); err != nil {
		return nil, err
	}
	defer v.drop(ctx, e, name)
	res, err := e.request(ctx, http.MethodGet, "/containers/"+url.PathEscape(name)+"/archive", url.Values{"path": {voiceList}}, nil, "")
	if err != nil {
		return nil, mapErr(err)
	}
	defer func() { _ = res.Body.Close() }()
	tr := tar.NewReader(io.LimitReader(res.Body, 2*local.MaxList))
	for {
		h, err := tr.Next()
		if err != nil {
			return nil, devices.ErrInvalid
		}
		if h.Typeflag == tar.TypeReg {
			return io.ReadAll(io.LimitReader(tr, local.MaxList+1))
		}
	}
}

func (v *Voice) drop(ctx context.Context, e *engine, name string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), voiceStop)
	defer cancel()
	if err := v.p.removeContainer(ctx, e, name); err != nil && !errors.Is(err, devices.ErrNotFound) {
		c, _ := v.p.config(ctx)
		c.Log.Warn("a speech container stays", "container", name, "err", err)
	}
}

// Start makes sure the container of role runs with this image and these folders, and says nothing of its sockets.
func (v *Voice) Start(ctx context.Context, role string, r local.Run) error {
	if !validImageRef(r.Image) {
		return devices.ErrInvalid
	}
	name := v.name(role)
	defer v.p.lock(name)()
	c, e := v.p.config(ctx)
	want := v.config(r.Image, r.Models)
	ci, err := v.p.inspect(ctx, e, name)
	switch {
	case err == nil && ci.Config.Labels[labelVoice] != v.owner:
		return devices.ErrExists
	case err == nil && ci.Config.Image == r.Image && maps.Equal(voiceLabels(ci.Config.Labels), want.Labels):
		return mapErr(v.p.startContainer(ctx, e, name))
	case err == nil:
		if err := v.p.removeContainer(ctx, e, name); err != nil {
			return err
		}
	case !errors.Is(err, devices.ErrNotFound):
		return err
	}
	if err := v.place(ctx, c, e, &want, r); err != nil {
		return err
	}
	if err := v.p.createContainer(ctx, e, name, want); err != nil {
		return err
	}
	return mapErr(v.p.startContainer(ctx, e, name))
}

func voiceLabels(all map[string]string) map[string]string {
	return map[string]string{labelVoice: all[labelVoice], labelVoiceModels: all[labelVoiceModels]}
}

// place gives the program the folders and the user they belong to.
func (v *Voice) place(ctx context.Context, c Config, e *engine, cc *containerConfig, r local.Run) error {
	uid, gid := os.Getuid(), os.Getgid()
	if uid == 0 {
		uid, gid = voiceUser, voiceUser
		if err := os.Chown(r.Sockets, uid, gid); err != nil {
			return err
		}
	}
	cc.User = fmt.Sprintf("%d:%d", uid, gid)
	models, sockets := r.Models, r.Sockets
	if c.Self != "" {
		self, err := v.p.inspect(ctx, e, c.Self)
		if err != nil {
			return err
		}
		if models, err = onHost(self, models); err != nil {
			return err
		}
		if sockets, err = onHost(self, sockets); err != nil {
			return err
		}
	}
	cc.HostConfig.Mounts = []mount{
		{Type: "bind", Source: sockets, Target: voiceSockets},
		{Type: "bind", Source: models, Target: voiceModels, ReadOnly: true},
	}
	return nil
}

func (v *Voice) Stop(ctx context.Context, role string) error {
	name := v.name(role)
	defer v.p.lock(name)()
	_, e := v.p.config(ctx)
	ci, err := v.p.inspect(ctx, e, name)
	if errors.Is(err, devices.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if ci.Config.Labels[labelVoice] != v.owner {
		return devices.ErrExists
	}
	return v.p.removeContainer(ctx, e, name)
}

// Said is the end of what the program wrote to its log.
func (v *Voice) Said(ctx context.Context, role string) []string {
	_, e := v.p.config(ctx)
	res, err := e.request(ctx, http.MethodGet, "/containers/"+url.PathEscape(v.name(role))+"/logs", url.Values{"stdout": {"1"}, "stderr": {"1"}, "tail": {"20"}}, nil, "")
	if err != nil {
		return nil
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil {
		return nil
	}
	return lastLines(b)
}

func (v *Voice) RemoveImage(ctx context.Context, ref string) error { return v.p.RemoveImage(ctx, ref) }
