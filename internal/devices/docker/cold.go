package docker

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/popcan-app/popcan/internal/coldmem"
	"github.com/popcan-app/popcan/internal/devices"
)

const (
	cgroupRoot   = "/sys/fs/cgroup"
	coldMemory   = 64 << 20
	maxColdWords = 256
)

func coldName(id string) string { return "popcan-" + id + "-cold" }

// CoolDown moves cold memory of the running phone to zram, a step each time more says so. It goes through a container of
// its own that gets one file of the phone's cgroup, the one that can only ask for memory back.
func (p *Provider) CoolDown(ctx context.Context, id string, more func() bool) (string, error) {
	if !devices.ValidID(id) {
		return coldmem.Failed, devices.ErrNotFound
	}
	c, e := p.config(ctx)
	place, end, err := p.coldFile(ctx, e, id)
	if err != nil || end != "" {
		return end, err
	}
	image, err := p.wantedSidecar(ctx, c, e, false)
	if err != nil {
		return coldmem.Failed, err
	}
	name := coldName(id)
	_ = p.removeContainer(ctx, e, name)
	if err := p.createContainer(ctx, e, name, coldConfig(image.ref, id, place)); err != nil {
		return coldmem.Failed, err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), runnerStop)
		defer cancel()
		_ = p.removeContainer(ctx, e, name)
	}()
	at := "/containers/" + url.PathEscape(name)
	rw, err := e.duplex(ctx, at+"/attach", url.Values{"stream": {"1"}, "stdin": {"1"}, "stdout": {"1"}})
	if err != nil {
		return coldmem.Failed, mapErr(err)
	}
	defer rw.Close()
	defer context.AfterFunc(ctx, func() { _ = rw.Close() })()
	if err := p.startContainer(ctx, e, name); err != nil {
		return coldmem.Failed, mapErr(err)
	}
	pr, pw := io.Pipe()
	defer pr.Close()
	go func() { _ = pw.CloseWithError(demux(pw, rw)) }()
	said := bufio.NewScanner(pr)
	said.Buffer(nil, maxColdWords)
	for more() {
		if _, err := io.WriteString(rw, "\n"); err != nil {
			return coldmem.Failed, devices.ErrUnavailable
		}
		var a coldmem.Answer
		if !said.Scan() || json.Unmarshal(said.Bytes(), &a) != nil {
			return coldmem.Failed, devices.ErrUnavailable
		}
		if a.End != "" {
			return a.End, nil
		}
	}
	return coldmem.Whole, nil
}

// coldFile asks Podman's own API, since the common one does not name the cgroup. A phone with a limit of memory has no
// swap, and the kernel would take pages of files instead.
func (p *Provider) coldFile(ctx context.Context, e *engine, id string) (place, end string, err error) {
	var ci struct {
		ID    string `json:"Id"`
		State struct {
			Running    bool
			CgroupPath string
		}
		HostConfig struct{ Memory int64 }
	}
	if err := e.do(ctx, http.MethodGet, "/libpod/containers/"+url.PathEscape(androidName(id))+"/json", nil, nil, &ci); err != nil {
		if errors.Is(err, errMissing) {
			return "", coldmem.Nothing, nil
		}
		return "", coldmem.Failed, mapErr(err)
	}
	if !ci.State.Running || ci.HostConfig.Memory > 0 {
		return "", coldmem.Nothing, nil
	}
	group := path.Clean("/" + ci.State.CgroupPath)
	if ci.ID == "" || !strings.Contains(path.Base(group), ci.ID) {
		return "", coldmem.Unsupported, nil
	}
	return cgroupRoot + group + "/memory.reclaim", "", nil
}

func coldConfig(image, id, place string) containerConfig {
	cc := containerConfig{Image: image, Cmd: []string{"sidecar", "cold"}, User: "0:0", Labels: map[string]string{labelDevice: id, labelRole: roleHelper}, OpenStdin: true, StdinOnce: true}
	hc := &cc.HostConfig
	hc.NetworkMode = "none"
	hc.CapDrop = []string{"ALL"}
	hc.SecurityOpt = []string{"no-new-privileges"}
	hc.ReadonlyRootfs = true
	hc.PidsLimit = 64
	hc.Memory = coldMemory
	hc.MemorySwap = hc.Memory
	hc.Mounts = []mount{{Type: "bind", Source: place, Target: coldmem.Reclaim}}
	hc.AutoRemove = true
	hc.LogConfig = &logConfig{Type: "none"}
	hc.RestartPolicy.Name = "no"
	return cc
}
