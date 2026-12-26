package docker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/phonefit"
)

var _ devices.DataFitter = (*Provider)(nil)

// fitCaps are what it needs to go through the data of every app and to give a new file the owner of the old one.
var fitCaps = []string{"CHOWN", "DAC_OVERRIDE", "FOWNER", "FSETID"}

// fitAnswer is how long a container that ended may take to hand over its last words.
const fitAnswer = 10 * time.Second

// roleKept is a volume with the files of apps that were put aside while a copy writes over the data.
const roleKept = "kept"

func keptVolume(id string) string { return "popcan-" + id + "-kept" }

// FitData runs in a container of Popcan's own with nothing but the data. A look works while the phone runs.
func (p *Provider) FitData(ctx context.Context, id string, j phonefit.Job) (phonefit.Report, error) {
	if !devices.ValidID(id) {
		return phonefit.Report{}, devices.ErrNotFound
	}
	if err := j.Check(); err != nil {
		return phonefit.Report{}, err
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	if !p.hasVolume(ctx, e, dataVolume(id)) {
		return phonefit.Report{}, devices.ErrNotFound
	}
	if !j.Look {
		if err := p.stoppedDevice(ctx, e, id); err != nil {
			return phonefit.Report{}, err
		}
		if err := p.dropTaker(ctx, c, e, id); err != nil {
			return phonefit.Report{}, err
		}
	}
	if j.Save {
		if err := p.removeVolume(ctx, e, keptVolume(id)); err != nil {
			return phonefit.Report{}, err
		}
	}
	if !j.Look && len(j.Kept) > 0 && (j.Save || !p.hasVolume(ctx, e, keptVolume(id))) {
		if err := p.createVolume(ctx, e, keptVolume(id), map[string]string{labelDevice: id, labelRole: roleKept}); err != nil {
			return phonefit.Report{}, err
		}
	}
	image, err := p.availableSidecar(ctx, c, e, id)
	if err != nil {
		return phonefit.Report{}, err
	}
	job, err := json.Marshal(j)
	if err != nil {
		return phonefit.Report{}, err
	}
	cc := containerConfig{Image: image.ref, Cmd: []string{"sidecar", "fit", string(job)}, User: "0:0", Labels: map[string]string{labelDevice: id, labelRole: roleHelper}}
	hc := &cc.HostConfig
	hc.NetworkMode = "none"
	hc.CapDrop = []string{"ALL"}
	hc.CapAdd = slices.Clone(fitCaps)
	hc.SecurityOpt = []string{"no-new-privileges"}
	hc.ReadonlyRootfs = true
	hc.PidsLimit = 64
	hc.Mounts = []mount{{Type: "volume", Source: dataVolume(id), Target: phonefit.Data, ReadOnly: j.Look || j.Save}}
	if !j.Look && len(j.Kept) > 0 {
		hc.Mounts = append(hc.Mounts, mount{Type: "volume", Source: keptVolume(id), Target: phonefit.Kept, ReadOnly: !j.Save})
	}
	hc.LogConfig = &logConfig{Type: "none"}
	hc.RestartPolicy.Name = "no"
	name := helperName(id)
	_ = p.removeContainer(ctx, e, name)
	if err := p.createContainer(ctx, e, name, cc); err != nil {
		return phonefit.Report{}, err
	}
	defer func() { _ = p.removeContainer(context.WithoutCancel(ctx), e, name) }()
	path := "/containers/" + url.PathEscape(name)
	said, err := attach(ctx, e, path, nil)
	if err != nil {
		return phonefit.Report{}, mapErr(err)
	}
	defer said.Close()
	if err := p.startContainer(ctx, e, name); err != nil {
		return phonefit.Report{}, mapErr(err)
	}
	answer := make(chan []byte, 1)
	go func() {
		pr, pw := io.Pipe()
		defer pr.Close()
		go func() { _ = pw.CloseWithError(demux(pw, said)) }()
		b, _ := io.ReadAll(io.LimitReader(pr, phonefit.MaxAnswer+1))
		answer <- b
	}()
	if err := e.do(ctx, http.MethodPost, path+"/wait", nil, nil, nil); err != nil {
		if errors.Is(err, errMissing) {
			return phonefit.Report{}, devices.ErrUnavailable
		}
		return phonefit.Report{}, mapErr(err)
	}
	select {
	case b := <-answer:
		r, err := phonefit.Read(b)
		if j.Save == (err != nil) && !j.Look && len(j.Kept) > 0 {
			// What was put aside is needed until it is back in its place.
			if rerr := errors.Join(p.removeContainer(ctx, e, name), p.removeVolume(ctx, e, keptVolume(id))); rerr != nil {
				c.Log.Warn("the files of apps that were put aside stay for now", "device", id, "err", rerr)
			}
		}
		return r, err
	case <-time.After(fitAnswer):
		return phonefit.Report{}, devices.ErrUnavailable
	case <-ctx.Done():
		return phonefit.Report{}, ctx.Err()
	}
}
