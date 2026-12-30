package docker

import (
	"archive/tar"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/binder"
	"github.com/popcan-app/popcan/internal/devices"
	engines "github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/sidecar"
	"github.com/popcan-app/popcan/internal/volcopy"
)

const (
	labelDevice   = "app.popcan.device"
	labelRole     = "app.popcan.role"
	labelName     = "app.popcan.name"
	labelKind     = "app.popcan.kind"
	labelCreated  = "app.popcan.created"
	labelIdentity = "app.popcan.identity"
	labelSnapshot = "app.popcan.snapshot"
	labelDMAHeap  = "app.popcan.dmaheap"
	labelImage    = "app.popcan.image"
	labelCA       = "app.popcan.ca"
	labelBinder   = "app.popcan.binder"
	labelData     = "app.popcan.data"
	labelPeer     = "app.popcan.peer"

	envCA = "POPCAN_CA_CERTS"

	roleAndroid  = "android"
	roleSidecar  = "sidecar"
	roleData     = "data"
	roleRun      = "run"
	roleSnapshot = "snapshot"
	roleHelper   = "helper"

	DefaultSidecarPort = 7300
	androidStop        = 30
	// androidPids is for the threads of all apps together. Podman's own 2048 were full after some minutes in a browser.
	androidPids  = 8192
	maxSnapshots = 32
)

var androidCaps = []string{
	"CHOWN", "DAC_OVERRIDE", "DAC_READ_SEARCH", "FOWNER", "FSETID", "KILL", "SETGID", "SETUID", "SETPCAP", "NET_BIND_SERVICE", "NET_ADMIN", "NET_RAW",
	"IPC_LOCK", "SYS_CHROOT", "SYS_PTRACE", "SYS_ADMIN", "SYS_BOOT", "SYS_NICE", "SYS_RESOURCE", "WAKE_ALARM", "BLOCK_SUSPEND", "BPF", "MKNOD",
}

var copyCaps = []string{"CHOWN", "DAC_OVERRIDE", "DAC_READ_SEARCH", "FOWNER", "FSETID", "MKNOD", "SETFCAP"}

type Config struct {
	Socket       string
	Image        string
	SidecarImage string
	Network      string
	Uplink       string
	ProcDevices  string
	// Proc is where the swap of the machine is read.
	Proc string
	Self string
	// Dir is a folder of this process that outlasts it, for the end of trials and the sockets of copies between machines.
	// Without one a phone does not move.
	Dir string
	// Keeps gives Self the same address on Network every time, so that a phone finds it again.
	Keeps       bool
	SidecarPort int
	Log         *slog.Logger
	// Find names the image a reference means by its digest, after it checked who built it, and the engine fetches that one.
	// An ErrUnsigned is a wrong signature. Without Find nothing is checked.
	Find func(ctx context.Context, ref string) (string, error)
	// CA is the device's own CA certificate (PEM), which the device trusts as a system
	// CA through POPCAN_CA_CERTS; nil or empty leaves the trust store alone.
	CA func(ctx context.Context, device string) []byte
}

type Provider struct {
	cfg   func(context.Context) Config
	now   func() time.Time
	clock clock
	// watching is true while WatchTrials runs.
	watching atomic.Bool
	// zram is the share a phone without end could have, as WatchSwap last dealt it out.
	zram atomic.Int64

	mu      sync.Mutex
	engines map[string]*engine
	locks   sync.Map
	pulls   sync.Map
	joining sync.Mutex
}

func New(cfg func(context.Context) Config, now func() time.Time) *Provider {
	if now == nil {
		now = time.Now
	}
	return &Provider{cfg: cfg, now: now, clock: hostClock(), engines: map[string]*engine{}}
}

func (p *Provider) config(ctx context.Context) (Config, *engine) {
	c := p.cfg(ctx)
	if c.Socket == "" {
		c.Socket = DefaultSocket
	}
	if c.Network == "" {
		c.Network = "popcan-devices"
	}
	if c.Uplink == "" {
		c.Uplink = "popcan-uplink"
	}
	if c.ProcDevices == "" {
		c.ProcDevices = binder.ProcDevices
	}
	if c.Proc == "" {
		c.Proc = "/proc"
	}
	if c.SidecarPort == 0 {
		c.SidecarPort = DefaultSidecarPort
	}
	if c.Log == nil {
		c.Log = slog.New(slog.DiscardHandler)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.engines[c.Socket]
	if !ok {
		e = newEngine(c.Socket)
		p.engines[c.Socket] = e
	}
	return c, e
}

func (p *Provider) lock(id string) func() {
	m, _ := p.locks.LoadOrStore(id, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func androidName(id string) string   { return "popcan-" + id }
func sidecarName(id string) string   { return "popcan-" + id + "-sidecar" }
func dataVolume(id string) string    { return "popcan-" + id + "-data" }
func runVolume(id string) string     { return "popcan-" + id + "-run" }
func helperName(id string) string    { return "popcan-" + id + "-copy" }
func snapVolume(id, s string) string { return "popcan-" + id + "-snap-" + s }

func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, devices.ErrNotFound), errors.Is(err, devices.ErrExists), errors.Is(err, devices.ErrInvalid),
		errors.Is(err, devices.ErrState), errors.Is(err, devices.ErrUnavailable), errors.Is(err, devices.ErrLimit),
		errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, errMissing):
		return devices.ErrNotFound
	case errors.Is(err, errConflict):
		return devices.ErrExists
	}
	return devices.ErrUnavailable
}

func randomID(prefix string) string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

type meta struct {
	ID       string
	Name     string
	Kind     devices.Kind
	Created  time.Time
	Identity map[string]string
	Res      devices.Resources
	DMAHeap  bool
	CA       []byte
}

func (m meta) labels(role string) map[string]string {
	l := map[string]string{labelDevice: m.ID, labelRole: role}
	if role == roleAndroid {
		ident, _ := json.Marshal(m.Identity)
		l[labelName] = m.Name
		l[labelKind] = string(m.Kind)
		l[labelCreated] = m.Created.UTC().Format(time.RFC3339)
		l[labelIdentity] = string(ident)
		if !m.DMAHeap {
			l[labelDMAHeap] = "off"
		}
		if len(m.CA) > 0 {
			l[labelCA] = caSum(m.CA)
		}
	}
	return l
}

func caSum(pem []byte) string {
	h := sha256.Sum256(pem)
	return hex.EncodeToString(h[:])
}

func (c Config) ca(ctx context.Context, id string) []byte {
	if c.CA == nil {
		return nil
	}
	return c.CA(ctx, id)
}

func metaFrom(ci containerInfo) meta {
	l := ci.Config.Labels
	m := meta{ID: l[labelDevice], Name: l[labelName], Kind: devices.Kind(l[labelKind]), DMAHeap: l[labelDMAHeap] != "off", Identity: map[string]string{}}
	m.Created, _ = time.Parse(time.RFC3339, l[labelCreated])
	_ = json.Unmarshal([]byte(l[labelIdentity]), &m.Identity)
	m.Res = devices.Resources{CPUMillis: int(ci.HostConfig.NanoCpus / 1e6), MemoryMiB: int(ci.HostConfig.Memory >> 20)}
	if l[labelCA] != "" {
		for _, kv := range ci.Config.Env {
			if v, ok := strings.CutPrefix(kv, envCA+"="); ok {
				m.CA = []byte(v)
			}
		}
	}
	return m
}

func bootArgs(k devices.Kind) []string {
	w, h, dpi := "1080", "2400", "420"
	if k == devices.Tablet {
		w, h, dpi = "1600", "2560", "320"
	}
	return []string{
		"qemu=1", "androidboot.hardware=redroid", "androidboot.redroid_gpu_mode=guest", "androidboot.use_memfd=true",
		"androidboot.redroid_width=" + w, "androidboot.redroid_height=" + h, "androidboot.redroid_dpi=" + dpi, "androidboot.redroid_fps=30",
	}
}

func (p *Provider) binder(c Config) (binder.Driver, error) {
	d, err := binder.Detect(func(string) ([]byte, error) { return os.ReadFile(c.ProcDevices) })
	if err != nil {
		c.Log.Warn("a phone cannot run on this host", "err", err)
		return d, devices.ErrHost
	}
	return d, nil
}

func (p *Provider) androidConfig(c Config, m meta, driver binder.Driver) containerConfig {
	cc := containerConfig{Image: c.Image, Cmd: bootArgs(m.Kind), Env: devices.IdentityEnv(m.Identity), Labels: m.labels(roleAndroid), StopTimeout: androidStop}
	if len(m.CA) > 0 {
		cc.Env = append(cc.Env, envCA+"="+string(m.CA))
	}
	hc := &cc.HostConfig
	hc.NetworkMode = c.Network
	hc.CapDrop = []string{"ALL"}
	hc.CapAdd = slices.Clone(androidCaps)
	hc.SecurityOpt = []string{"apparmor=unconfined"}
	for _, d := range []string{"/dev/fuse", "/dev/net/tun", "/dev/loop-control"} {
		hc.Devices = append(hc.Devices, deviceMapping{PathOnHost: d, PathInContainer: d, CgroupPermissions: "rwm"})
	}
	hc.Devices = append(hc.Devices, deviceMapping{PathOnHost: "/dev/null", PathInContainer: "/dev/kmsg", CgroupPermissions: "rwm"})
	if m.DMAHeap {
		hc.Devices = append(hc.Devices, deviceMapping{PathOnHost: "/dev/dma_heap/system", PathInContainer: "/dev/dma_heap/system", CgroupPermissions: "rwm"})
	}
	cc.Labels[labelBinder] = driver.ID()
	hc.DeviceCgroupRules = append([]string{"b 7:* rwm"}, driver.Rules()...)
	hc.CgroupnsMode = "private"
	hc.Mounts = []mount{{Type: "volume", Source: dataVolume(m.ID), Target: "/data"}}
	hc.NanoCpus = int64(m.Res.CPUMillis) * 1e6
	if m.Res.MemoryMiB > 0 {
		hc.Memory = int64(m.Res.MemoryMiB) << 20
		hc.MemorySwap = p.withSwap(c, hc.Memory)
	}
	hc.PidsLimit = androidPids
	hc.LogConfig = cappedLog()
	hc.RestartPolicy.Name = "no"
	return cc
}

func (p *Provider) sidecarConfig(c Config, image sidecarImage, m meta) containerConfig {
	cc := containerConfig{
		Image:  image.ref,
		Cmd:    []string{"sidecar", "-listen", ":" + strconv.Itoa(c.SidecarPort), "-token-file", "/run/popcan/token"},
		User:   "0:0",
		Labels: m.labels(roleSidecar),
	}
	if image.id != "" {
		cc.Labels[labelImage] = image.id
	}
	hc := &cc.HostConfig
	hc.NetworkMode = "container:" + androidName(m.ID)
	hc.CapDrop = []string{"ALL"}
	hc.SecurityOpt = []string{"no-new-privileges"}
	hc.ReadonlyRootfs = true
	hc.Tmpfs = map[string]string{"/tmp": "rw,noexec,nosuid,size=16m"}
	hc.PidsLimit = sidecar.ContainerPids
	hc.Memory = sidecar.ContainerMemory
	hc.MemorySwap = hc.Memory
	hc.Mounts = []mount{{Type: "volume", Source: runVolume(m.ID), Target: "/run/popcan"}}
	hc.LogConfig = cappedLog()
	hc.RestartPolicy.Name = "no"
	return cc
}

func (p *Provider) ensureImage(ctx context.Context, e *engine, ref string) error {
	if ref == "" {
		return devices.ErrUnavailable
	}
	var img imageInfo
	if err := e.do(ctx, http.MethodGet, "/images/"+ref+"/json", nil, nil, &img); err == nil {
		p.pin(ctx, e, ref, img.RepoTags)
		return nil
	} else if !errors.Is(err, errMissing) {
		return mapErr(err)
	}
	return p.pull(ctx, e, ref, nil)
}

func (p *Provider) HasImage(ctx context.Context) (bool, error) {
	c, e := p.config(ctx)
	if !validImageRef(c.Image) {
		return false, devices.ErrInvalid
	}
	err := e.do(ctx, http.MethodGet, "/images/"+c.Image+"/json", nil, nil, nil)
	if errors.Is(err, errMissing) {
		return false, nil
	}
	return err == nil, mapErr(err)
}

func (p *Provider) FetchImage(ctx context.Context, said func(devices.Fetched)) error {
	c, e := p.config(ctx)
	if !validImageRef(c.Image) {
		return devices.ErrInvalid
	}
	if _, err := p.binder(c); err != nil {
		return err
	}
	return p.pull(ctx, e, c.Image, said)
}

// pullTurn lets one pull of an image run at a time: Podman would download it once for each. Who waited then finds its layers here.
func (p *Provider) pullTurn(ctx context.Context, ref string) (func(), error) {
	v, _ := p.pulls.LoadOrStore(ref, make(chan struct{}, 1))
	turn := v.(chan struct{})
	select {
	case turn <- struct{}{}:
		return func() { <-turn }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (p *Provider) pull(ctx context.Context, e *engine, ref string, said func(devices.Fetched)) error {
	// Docker downloads every tag of a name that has none.
	if !strings.ContainsAny(ref[strings.LastIndexByte(ref, '/')+1:], ":@") {
		ref += ":latest"
	}
	done, err := p.pullTurn(ctx, ref)
	if err != nil {
		return err
	}
	defer done()
	var tell func(engines.Fetched)
	if said != nil {
		tell = func(f engines.Fetched) { said(devices.Fetched(f)) }
	}
	c, _ := p.config(ctx)
	found := ref
	if c.Find != nil {
		switch found, err = c.Find(ctx, ref); {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, devices.ErrUnsigned):
			return devices.ErrUnsigned
		case err != nil:
			return devices.ErrDownload
		}
	}
	switch err := e.Pull(ctx, found, tell); {
	case errors.Is(err, engines.ErrFull):
		return devices.ErrDiskFull
	case err != nil:
		return devices.ErrDownload
	}
	if found != ref && !strings.Contains(ref, "@") {
		at := strings.LastIndexByte(ref, ':')
		if err := e.do(ctx, http.MethodPost, "/images/"+found+"/tag", url.Values{"repo": {ref[:at]}, "tag": {ref[at+1:]}}, nil, nil); err != nil {
			return mapErr(err)
		}
	}
	p.pin(ctx, e, ref, nil)
	return nil
}

func sameImage(a, b string) bool {
	return a != "" && strings.TrimPrefix(a, "sha256:") == strings.TrimPrefix(b, "sha256:")
}

func (p *Provider) imageID(ctx context.Context, e *engine, ref string) (string, error) {
	var out struct {
		ID string `json:"Id"`
	}
	if err := e.do(ctx, http.MethodGet, "/images/"+ref+"/json", nil, nil, &out); err != nil || out.ID == "" {
		return "", devices.ErrUnavailable
	}
	return out.ID, nil
}

func validImageRef(ref string) bool {
	if ref == "" || len(ref) > 255 || strings.Contains(ref, "..") {
		return false
	}
	for _, r := range ref {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && !strings.ContainsRune("._-/:@", r) {
			return false
		}
	}
	return true
}

func (p *Provider) UpdateImage(ctx context.Context, id, ref string) (devices.ImageChange, error) {
	if !devices.ValidID(id) {
		return devices.ImageChange{}, devices.ErrNotFound
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	a, err := p.inspect(ctx, e, androidName(id))
	if err != nil {
		return devices.ImageChange{}, err
	}
	if a.State.Running {
		return devices.ImageChange{}, devices.ErrState
	}
	if ref == "" {
		ref = c.Image
	}
	if !validImageRef(ref) {
		return devices.ImageChange{}, devices.ErrInvalid
	}
	to, err := p.imageID(ctx, e, ref)
	if err != nil {
		return devices.ImageChange{}, err
	}
	ch := devices.ImageChange{From: a.ImageID, To: to, Changed: !sameImage(to, a.ImageID)}
	if !ch.Changed {
		return ch, nil
	}
	c.Image = ref
	if err := p.recreate(ctx, c, e, metaFrom(a), a); err != nil {
		return devices.ImageChange{}, err
	}
	c.Log.Info("device image changed", "device", id)
	return ch, nil
}

func (p *Provider) RemoveImage(ctx context.Context, ref string) error {
	if !validImageRef(ref) {
		return devices.ErrInvalid
	}
	_, e := p.config(ctx)
	return dropImage(ctx, e, ref)
}

// dropUnnamed leaves an image somebody else gave a tag: Docker would remove that tag with it, also without force.
func dropUnnamed(ctx context.Context, e *engine, id string) error {
	img, err := unpin(ctx, e, id)
	if err != nil || len(img.names()) > 0 {
		return err
	}
	return deleteImage(ctx, e, id)
}

func dropImage(ctx context.Context, e *engine, ref string) error {
	if _, err := unpin(ctx, e, ref); err != nil {
		return err
	}
	return deleteImage(ctx, e, ref)
}

// unpin takes Popcan's own names off: an image with several is not removed without force.
func unpin(ctx context.Context, e *engine, ref string) (imageInfo, error) {
	var img imageInfo
	err := e.do(ctx, http.MethodGet, "/images/"+ref+"/json", nil, nil, &img)
	if errors.Is(err, errMissing) {
		return img, nil
	}
	if err != nil {
		return img, mapErr(err)
	}
	for _, tag := range img.RepoTags {
		if pinned(tag) {
			_ = e.do(ctx, http.MethodDelete, "/images/"+url.PathEscape(tag), nil, nil, nil)
		}
	}
	return img, nil
}

func deleteImage(ctx context.Context, e *engine, ref string) error {
	err := e.do(ctx, http.MethodDelete, "/images/"+url.PathEscape(ref), nil, nil, nil)
	switch {
	case errors.Is(err, errMissing):
		return nil
	case errors.Is(err, errConflict):
		return devices.ErrState
	}
	return mapErr(err)
}

func (p *Provider) PullImage(ctx context.Context, id string, said func(devices.Fetched)) (devices.ImageChange, error) {
	if !devices.ValidID(id) {
		return devices.ImageChange{}, devices.ErrNotFound
	}
	c, e := p.config(ctx)
	a, err := p.inspect(ctx, e, androidName(id))
	if err != nil {
		return devices.ImageChange{}, err
	}
	if !validImageRef(c.Image) {
		return devices.ImageChange{}, devices.ErrInvalid
	}
	if !strings.HasPrefix(c.Image, "sha256:") {
		if err := p.pull(ctx, e, c.Image, said); err != nil {
			return devices.ImageChange{}, err
		}
	}
	to, err := p.imageID(ctx, e, c.Image)
	if err != nil {
		return devices.ImageChange{}, err
	}
	return devices.ImageChange{From: a.ImageID, To: to, Changed: !sameImage(to, a.ImageID)}, nil
}

func (p *Provider) DataUsage(ctx context.Context, id string) (int64, error) {
	if !devices.ValidID(id) {
		return 0, devices.ErrNotFound
	}
	_, e := p.config(ctx)
	if _, err := p.inspect(ctx, e, androidName(id)); err != nil {
		return 0, err
	}
	var df struct {
		Volumes []struct {
			Name      string `json:"Name"`
			UsageData struct {
				Size int64 `json:"Size"`
			} `json:"UsageData"`
		} `json:"Volumes"`
	}
	if err := e.do(ctx, http.MethodGet, "/system/df", url.Values{"type": {"volume"}}, nil, &df); err != nil {
		return 0, mapErr(err)
	}
	for _, v := range df.Volumes {
		if v.Name == dataVolume(id) && v.UsageData.Size >= 0 {
			return v.UsageData.Size, nil
		}
	}
	return 0, devices.ErrUnavailable
}

func (p *Provider) ensureNetwork(ctx context.Context, c Config, e *engine) error {
	if err := p.network(ctx, e, c.Network, c.Network != c.Uplink); err != nil {
		return err
	}
	if c.Uplink != c.Network {
		if err := p.network(ctx, e, c.Uplink, false); err != nil {
			return err
		}
	}
	if c.Self != "" {
		_ = p.joinSelf(ctx, c, e)
	}
	return nil
}

func (p *Provider) network(ctx context.Context, e *engine, name string, internal bool) error {
	err := e.do(ctx, http.MethodGet, "/networks/"+url.PathEscape(name), nil, nil, nil)
	if !errors.Is(err, errMissing) {
		return mapErr(err)
	}
	labels := map[string]string{labelRole: "network"}
	// Only Podman's own API closes a network to its resolver. The tests with a phone run on Docker too, which has none.
	if internal {
		if err = e.createInternal(ctx, name, labels); !errors.Is(err, errMissing) {
			return mapErr(err)
		}
	}
	body := map[string]any{"Name": name, "Driver": "bridge", "Internal": internal, "CheckDuplicate": true, "Labels": labels}
	err = e.do(ctx, http.MethodPost, "/networks/create", nil, body, nil)
	if errors.Is(err, errConflict) {
		err = nil
	}
	return mapErr(err)
}

func (p *Provider) connectUplink(ctx context.Context, c Config, e *engine, a containerInfo) error {
	if c.Uplink == c.Network {
		return nil
	}
	if _, ok := a.NetworkSettings.Networks[c.Uplink]; ok {
		return nil
	}
	if err := p.network(ctx, e, c.Uplink, false); err != nil {
		return err
	}
	err := e.do(ctx, http.MethodPost, "/networks/"+url.PathEscape(c.Uplink)+"/connect", nil, map[string]string{"Container": a.Name}, nil)
	if errors.Is(err, errConflict) {
		return nil
	}
	return mapErr(err)
}

func (p *Provider) createVolume(ctx context.Context, e *engine, name string, labels map[string]string) error {
	return mapErr(e.do(ctx, http.MethodPost, "/volumes/create", nil, map[string]any{"Name": name, "Labels": labels}, nil))
}

// hasVolume says yes when the engine gives no clear answer.
func (p *Provider) hasVolume(ctx context.Context, e *engine, name string) bool {
	err := e.do(ctx, http.MethodGet, "/volumes/"+url.PathEscape(name), nil, nil, nil)
	return !errors.Is(err, errMissing)
}

func (p *Provider) DataID(ctx context.Context, id string) (string, error) {
	if !devices.ValidID(id) {
		return "", devices.ErrNotFound
	}
	_, e := p.config(ctx)
	var v volumeInfo
	err := e.do(ctx, http.MethodGet, "/volumes/"+url.PathEscape(dataVolume(id)), nil, nil, &v)
	return v.Labels[labelData], mapErr(err)
}

func (p *Provider) createContainerRaw(ctx context.Context, e *engine, name string, cc containerConfig) error {
	return e.do(ctx, http.MethodPost, "/containers/create", url.Values{"name": {name}}, cc, nil)
}

func (p *Provider) createContainer(ctx context.Context, e *engine, name string, cc containerConfig) error {
	return mapErr(p.createContainerRaw(ctx, e, name, cc))
}

func (p *Provider) removeContainer(ctx context.Context, e *engine, name string) error {
	err := e.do(ctx, http.MethodDelete, "/containers/"+url.PathEscape(name), url.Values{"force": {"1"}, "v": {"1"}}, nil, nil)
	if errors.Is(err, errMissing) {
		return nil
	}
	return mapErr(err)
}

func (p *Provider) removeVolume(ctx context.Context, e *engine, name string) error {
	err := e.do(ctx, http.MethodDelete, "/volumes/"+url.PathEscape(name), nil, nil, nil)
	if errors.Is(err, errMissing) {
		return nil
	}
	return mapErr(err)
}

func tokenArchive(token string) []byte {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{Name: "token", Mode: 0o400, Size: int64(len(token)), Uid: 0, Gid: 0, ModTime: time.Unix(0, 0)})
	_, _ = tw.Write([]byte(token))
	_ = tw.Close()
	return buf.Bytes()
}

func (p *Provider) createContainers(ctx context.Context, c Config, e *engine, m meta, image sidecarImage) error {
	driver, err := p.binder(c)
	if err != nil {
		return err
	}
	err = p.createContainerRaw(ctx, e, androidName(m.ID), p.androidConfig(c, m, driver))
	var ee *engineError
	if errors.As(err, &ee) && m.DMAHeap && strings.Contains(ee.Message, "dma_heap") {
		m.DMAHeap = false
		err = p.createContainerRaw(ctx, e, androidName(m.ID), p.androidConfig(c, m, driver))
	}
	if err != nil {
		return mapErr(err)
	}
	if err := p.connectUplink(ctx, c, e, containerInfo{Name: androidName(m.ID)}); err != nil {
		return err
	}
	return p.createContainer(ctx, e, sidecarName(m.ID), p.sidecarConfig(c, image, m))
}

func (p *Provider) Create(ctx context.Context, spec devices.Spec) (devices.Device, error) {
	if err := spec.Validate(); err != nil {
		return devices.Device{}, err
	}
	defer p.lock(spec.ID)()
	c, e := p.config(ctx)
	if _, err := p.inspect(ctx, e, androidName(spec.ID)); err == nil {
		return devices.Device{}, devices.ErrExists
	} else if !errors.Is(err, devices.ErrNotFound) {
		return devices.Device{}, err
	}
	if err := p.ensureImage(ctx, e, c.Image); err != nil {
		return devices.Device{}, err
	}
	image, err := p.wantedSidecar(ctx, c, e, true)
	if err != nil {
		return devices.Device{}, err
	}
	if err := p.ensureNetwork(ctx, c, e); err != nil {
		return devices.Device{}, err
	}
	m := meta{ID: spec.ID, Name: spec.Name, Kind: spec.Kind, Created: p.now().UTC().Truncate(time.Second), Identity: spec.Identity, Res: spec.Resources, DMAHeap: true, CA: c.ca(ctx, spec.ID)}
	if m.Identity == nil {
		m.Identity = map[string]string{}
	}
	left := p.hasVolume(ctx, e, dataVolume(m.ID))
	if left && spec.DataID != "" {
		if has, err := p.DataID(ctx, m.ID); err != nil {
			return devices.Device{}, err
		} else if has != spec.DataID {
			return devices.Device{}, devices.ErrExists
		}
	}
	if !left {
		if err := p.forget(ctx, c, e, m.ID); err != nil {
			return devices.Device{}, err
		}
	}
	data := m.labels(roleData)
	data[labelData] = cmp.Or(spec.DataID, randomID("d"))
	err = p.createVolume(ctx, e, dataVolume(m.ID), data)
	if err == nil {
		err = p.createVolume(ctx, e, runVolume(m.ID), m.labels(roleRun))
	}
	if err == nil {
		err = p.createContainers(ctx, c, e, m, image)
	}
	if err == nil {
		err = p.putToken(ctx, e, m.ID, spec.SidecarToken)
	}
	if errors.Is(err, devices.ErrExists) {
		return devices.Device{}, devices.ErrExists
	}
	if err != nil {
		p.purge(context.WithoutCancel(ctx), e, m.ID, left)
		return devices.Device{}, err
	}
	c.Log.Info("device created", "device", m.ID)
	return p.Get(ctx, m.ID)
}

func (p *Provider) putToken(ctx context.Context, e *engine, id, token string) error {
	return mapErr(e.doRaw(ctx, http.MethodPut, "/containers/"+url.PathEscape(sidecarName(id))+"/archive", url.Values{"path": {"/run/popcan"}}, tokenArchive(token), "application/x-tar"))
}

// WriteToken leaves a running sidecar alone, which has read its token already. One that is missing is made by Start on
// the volume that keeps the token.
func (p *Provider) WriteToken(ctx context.Context, id, token string) error {
	if !devices.ValidID(id) {
		return devices.ErrNotFound
	}
	defer p.lock(id)()
	_, e := p.config(ctx)
	s, err := p.inspect(ctx, e, sidecarName(id))
	if errors.Is(err, devices.ErrNotFound) || err == nil && s.State.Running {
		return nil
	}
	if err != nil {
		return err
	}
	return p.putToken(ctx, e, id, token)
}

// purge takes back a device that could not be made. Data that was there before stays.
func (p *Provider) purge(ctx context.Context, e *engine, id string, keepData bool) {
	_ = p.removeContainer(ctx, e, sidecarName(id))
	_ = p.removeContainer(ctx, e, androidName(id))
	_ = p.removeContainer(ctx, e, helperName(id))
	if !keepData {
		_ = p.removeVolume(ctx, e, dataVolume(id))
	}
	_ = p.removeVolume(ctx, e, runVolume(id))
}

func (p *Provider) inspect(ctx context.Context, e *engine, name string) (containerInfo, error) {
	var ci containerInfo
	if err := e.do(ctx, http.MethodGet, "/containers/"+url.PathEscape(name)+"/json", nil, nil, &ci); err != nil {
		return ci, mapErr(err)
	}
	return ci, nil
}

func (p *Provider) device(c Config, android containerInfo, sidecar *containerInfo) devices.Device {
	m := metaFrom(android)
	d := devices.Device{ID: m.ID, Name: m.Name, Kind: m.Kind, Resources: m.Res, Identity: m.Identity, Image: android.Config.Image, ImageID: android.ImageID, Created: m.Created}
	switch android.State.Status {
	case "running":
		d.State = devices.Starting
		if sidecar != nil && sidecar.State.Running {
			d.State = devices.Running
		}
	case "restarting":
		d.State = devices.Starting
	case "dead":
		d.State = devices.Failed
	case "exited":
		d.State = devices.Stopped
		if android.State.ExitCode != 0 && android.State.ExitCode != 137 && android.State.ExitCode != 143 {
			d.State = devices.Failed
		}
	default:
		d.State = devices.Stopped
	}
	if d.State == devices.Running {
		if n, ok := android.NetworkSettings.Networks[c.Network]; ok && n.IPAddress != "" {
			d.Endpoint = "http://" + n.IPAddress + ":" + strconv.Itoa(c.SidecarPort)
		} else {
			d.State = devices.Starting
		}
	}
	return d
}

func (p *Provider) Get(ctx context.Context, id string) (devices.Device, error) {
	if !devices.ValidID(id) {
		return devices.Device{}, devices.ErrNotFound
	}
	c, e := p.config(ctx)
	a, err := p.inspect(ctx, e, androidName(id))
	if err != nil {
		return devices.Device{}, err
	}
	if a.Config.Labels[labelDevice] != id || a.Config.Labels[labelRole] != roleAndroid {
		return devices.Device{}, devices.ErrNotFound
	}
	var sc *containerInfo
	if s, err := p.inspect(ctx, e, sidecarName(id)); err == nil {
		sc = &s
	}
	return p.device(c, a, sc), nil
}

func (p *Provider) List(ctx context.Context) ([]devices.Device, error) {
	_, e := p.config(ctx)
	var summaries []struct {
		ID     string            `json:"Id"`
		Labels map[string]string `json:"Labels"`
	}
	if err := e.do(ctx, http.MethodGet, "/containers/json", mergeQ(url.Values{"all": {"1"}}, filters(map[string][]string{"label": {labelRole + "=" + roleAndroid}})), nil, &summaries); err != nil {
		return nil, mapErr(err)
	}
	out := make([]devices.Device, 0, len(summaries))
	for _, s := range summaries {
		id := s.Labels[labelDevice]
		if !devices.ValidID(id) {
			continue
		}
		d, err := p.Get(ctx, id)
		if err == nil {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b devices.Device) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

func mergeQ(a, b url.Values) url.Values {
	maps.Copy(a, b)
	return a
}

func (p *Provider) startContainer(ctx context.Context, e *engine, name string) error {
	err := e.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(name)+"/start", nil, nil, nil)
	if errors.Is(err, errNotMod) {
		return nil
	}
	// Podman's words for a container whose stop is not over.
	var ee *engineError
	if errors.As(err, &ee) && strings.Contains(ee.Message, "container state improper") {
		return devices.ErrState
	}
	return err
}

func (p *Provider) Start(ctx context.Context, id string) error {
	if !devices.ValidID(id) {
		return devices.ErrNotFound
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	if err := p.dropTrial(ctx, c, e, id); err != nil {
		return err
	}
	return p.start(ctx, c, e, id)
}

func (p *Provider) start(ctx context.Context, c Config, e *engine, id string) error {
	a, err := p.inspect(ctx, e, androidName(id))
	if err != nil {
		return err
	}
	if err := p.whole(ctx, c, e, id); err != nil {
		return err
	}
	if err := p.dropTaker(ctx, c, e, id); err != nil {
		return err
	}
	if a.HostConfig.PidsLimit != androidPids {
		if err := e.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(androidName(id))+"/update", nil, map[string]int64{"PidsLimit": androidPids}, nil); err != nil {
			c.Log.Warn("the phone's limit of threads not updated", "device", id)
		}
	}
	if err := p.shareSwap(ctx, c, e, a); err != nil {
		c.Log.Warn("the phone's share of zram not updated", "device", id, "err", err)
	}
	if a.State.Running {
		if s, err := p.inspect(ctx, e, sidecarName(id)); err == nil && s.State.Running {
			return nil
		}
	}
	if !a.State.Running {
		if a, err = p.refresh(ctx, c, e, a); err != nil {
			return err
		}
		a.Name = androidName(id)
		if err := p.connectUplink(ctx, c, e, a); err != nil {
			return err
		}
	}
	if err := p.ensureSidecar(ctx, c, e, metaFrom(a)); err != nil {
		return err
	}
	if err := p.startAndroid(ctx, c, e, a); err != nil {
		return err
	}
	s, err := p.inspect(ctx, e, sidecarName(id))
	if err != nil {
		return err
	}
	if s.HostConfig.Memory != sidecar.ContainerMemory || s.HostConfig.PidsLimit != sidecar.ContainerPids {
		body := map[string]int64{"Memory": sidecar.ContainerMemory, "MemorySwap": sidecar.ContainerMemory, "PidsLimit": sidecar.ContainerPids}
		if err := e.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(sidecarName(id))+"/update", nil, body, nil); err != nil {
			c.Log.Warn("sidecar limits not updated", "device", id)
		}
	}
	if s.State.Running {
		return mapErr(e.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(sidecarName(id))+"/restart", url.Values{"t": {"2"}}, nil, nil))
	}
	return mapErr(p.startContainer(ctx, e, sidecarName(id)))
}

func (p *Provider) startAndroid(ctx context.Context, c Config, e *engine, a containerInfo) error {
	m := metaFrom(a)
	err := p.startContainer(ctx, e, androidName(m.ID))
	var ee *engineError
	if errors.As(err, &ee) && strings.Contains(ee.Message, "dma_heap") {
		m.DMAHeap = false
		if err := p.recreate(ctx, c, e, m, a); err != nil {
			return err
		}
		err = p.startContainer(ctx, e, androidName(m.ID))
	}
	return mapErr(err)
}

// refresh recreates a stopped device whose container lacks its current CA or allows
// other binder devices than the kernel has now, on the image it runs (by digest when its
// tag has moved since). Volumes are kept.
func (p *Provider) refresh(ctx context.Context, c Config, e *engine, a containerInfo) (containerInfo, error) {
	driver, err := p.binder(c)
	if err != nil {
		return a, err
	}
	m := metaFrom(a)
	want := c.ca(ctx, m.ID)
	newCA := len(want) > 0 && a.Config.Labels[labelCA] != caSum(want)
	newBinder := a.Config.Labels[labelBinder] != driver.ID()
	if !newCA && !newBinder {
		return a, nil
	}
	if newCA {
		m.CA = want
	}
	c.Image = a.Config.Image
	if id, err := p.imageID(ctx, e, a.Config.Image); err != nil || !sameImage(id, a.ImageID) {
		c.Image = a.ImageID
	}
	if err := p.recreate(ctx, c, e, m, a); err != nil {
		return a, err
	}
	c.Log.Info("device containers recreated for this boot", "device", m.ID, "ca", newCA, "binder", newBinder)
	return p.inspect(ctx, e, androidName(m.ID))
}

func (p *Provider) Stale(ctx context.Context, id string) (bool, error) {
	if !devices.ValidID(id) {
		return false, devices.ErrNotFound
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	a, err := p.inspect(ctx, e, androidName(id))
	if err != nil || !a.State.Running {
		return false, err
	}
	driver, err := p.binder(c)
	if err != nil {
		return false, err
	}
	if label, ok := a.Config.Labels[labelBinder]; ok {
		return label != driver.ID(), nil
	}
	return slices.ContainsFunc(driver.Rules(), func(rule string) bool { return !slices.Contains(a.HostConfig.DeviceCgroupRules, rule) }), nil
}

func (p *Provider) recreate(ctx context.Context, c Config, e *engine, m meta, a containerInfo) error {
	image, err := p.availableSidecar(ctx, c, e, m.ID)
	if err != nil {
		return err
	}
	if err := p.removeContainer(ctx, e, sidecarName(m.ID)); err != nil {
		return err
	}
	if err := p.removeContainer(ctx, e, androidName(m.ID)); err != nil {
		return err
	}
	if c.Image == "" {
		c.Image = a.Config.Image
	}
	if err := p.ensureNetwork(ctx, c, e); err != nil {
		return err
	}
	return p.createContainers(ctx, c, e, m, image)
}

func (p *Provider) stopContainer(ctx context.Context, e *engine, name string, secs int) error {
	err := e.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(name)+"/stop", url.Values{"t": {strconv.Itoa(secs)}}, nil, nil)
	if errors.Is(err, errNotMod) || errors.Is(err, errMissing) {
		return nil
	}
	return mapErr(err)
}

func (p *Provider) Stop(ctx context.Context, id string) error {
	if !devices.ValidID(id) {
		return devices.ErrNotFound
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	if err := p.stop(ctx, e, id); err != nil {
		return err
	}
	return p.dropTrial(ctx, c, e, id)
}

func (p *Provider) stop(ctx context.Context, e *engine, id string) error {
	if _, err := p.inspect(ctx, e, androidName(id)); err != nil {
		return err
	}
	if err := p.stopContainer(ctx, e, sidecarName(id), 2); err != nil {
		return err
	}
	return p.stopContainer(ctx, e, androidName(id), androidStop)
}

func (p *Provider) Delete(ctx context.Context, id string) error {
	if !devices.ValidID(id) {
		return devices.ErrNotFound
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	snaps, err := p.snapshots(ctx, e, id)
	if err != nil {
		return err
	}
	if _, err := p.inspect(ctx, e, androidName(id)); err != nil {
		// A deletion that was cut off after the containers left the volumes.
		if !errors.Is(err, devices.ErrNotFound) || len(snaps) == 0 && !p.hasVolume(ctx, e, dataVolume(id)) && !p.hasVolume(ctx, e, runVolume(id)) {
			return err
		}
	}
	if err := p.removeContainer(ctx, e, sidecarName(id)); err != nil {
		return err
	}
	if err := p.removeContainer(ctx, e, androidName(id)); err != nil {
		return err
	}
	_ = p.removeContainer(ctx, e, helperName(id))
	if err := errors.Join(p.dropCarry(ctx, c, e, id), p.dropTrial(ctx, c, e, id)); err != nil {
		return err
	}
	for _, s := range snaps {
		if err := p.removeVolume(ctx, e, snapVolume(id, s.ID)); err != nil {
			return err
		}
	}
	for _, v := range []string{keptVolume(id), dataVolume(id)} {
		if err := p.removeVolume(ctx, e, v); err != nil {
			return err
		}
	}
	return errors.Join(p.removeVolume(ctx, e, runVolume(id)), p.forget(ctx, c, e, id))
}

func (p *Provider) Update(ctx context.Context, id string, r devices.Resources) error {
	if !devices.ValidID(id) {
		return devices.ErrNotFound
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	a, err := p.inspect(ctx, e, androidName(id))
	if err != nil {
		return err
	}
	if !r.Valid() {
		return devices.ErrInvalid
	}
	m := metaFrom(a)
	if a.State.Running {
		if r.CPUMillis == 0 || r.MemoryMiB == 0 {
			return devices.ErrState
		}
		limit := int64(r.MemoryMiB) << 20
		body := map[string]int64{"Memory": limit, "MemorySwap": p.withSwap(c, limit)}
		if e.Podman(ctx) {
			// Podman takes NanoCpus only when it makes a container and passes over it here without a word.
			body["CpuPeriod"], body["CpuQuota"] = 100000, int64(r.CPUMillis)*100
		} else {
			body["NanoCpus"] = int64(r.CPUMillis) * 1e6
		}
		return mapErr(e.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(androidName(id))+"/update", nil, body, nil))
	}
	m.Res = r
	c.Image = a.Config.Image
	return p.recreate(ctx, c, e, m, a)
}

func (p *Provider) snapshots(ctx context.Context, e *engine, id string) ([]devices.Snapshot, error) {
	var res struct {
		Volumes []volumeInfo `json:"Volumes"`
	}
	q := filters(map[string][]string{"label": {labelDevice + "=" + id, labelRole + "=" + roleSnapshot}})
	if err := e.do(ctx, http.MethodGet, "/volumes", q, nil, &res); err != nil {
		return nil, mapErr(err)
	}
	out := []devices.Snapshot{}
	prefix := "popcan-" + id + "-snap-"
	for _, v := range res.Volumes {
		sid, ok := strings.CutPrefix(v.Name, prefix)
		if !ok || v.Labels[labelDevice] != id || v.Labels[labelRole] != roleSnapshot || !devices.ValidID(sid) {
			continue
		}
		created, _ := time.Parse(time.RFC3339, v.Labels[labelCreated])
		s := devices.Snapshot{ID: sid, DeviceID: id, Name: v.Labels[labelSnapshot], Created: created}
		if n, err := strconv.ParseUint(v.Labels[labelPeer], 10, 32); err == nil {
			s.Peer = new(uint32(n))
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b devices.Snapshot) int {
		return cmp.Or(a.Created.Compare(b.Created), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func (p *Provider) stoppedDevice(ctx context.Context, e *engine, id string) error {
	a, err := p.inspect(ctx, e, androidName(id))
	if err != nil {
		return err
	}
	if a.State.Running || a.State.Status == "restarting" {
		return devices.ErrState
	}
	return nil
}

func (p *Provider) copyVolume(ctx context.Context, c Config, e *engine, id, from, to string, clean bool) (int64, error) {
	image, err := p.availableSidecar(ctx, c, e, id)
	if err != nil {
		return 0, err
	}
	cmd := []string{"sidecar", "copy"}
	if clean {
		cmd = append(cmd, "-clean")
	}
	cc := containerConfig{Image: image.ref, Cmd: append(cmd, "/from", "/to"), User: "0:0", Labels: map[string]string{labelDevice: id, labelRole: roleHelper}}
	hc := &cc.HostConfig
	hc.NetworkMode = "none"
	hc.CapDrop = []string{"ALL"}
	hc.CapAdd = slices.Clone(copyCaps)
	hc.SecurityOpt = []string{"no-new-privileges"}
	hc.ReadonlyRootfs = true
	hc.PidsLimit = 64
	hc.Mounts = []mount{{Type: "volume", Source: from, Target: "/from", ReadOnly: true}, {Type: "volume", Source: to, Target: "/to"}}
	hc.LogConfig = &logConfig{Type: "none"}
	hc.RestartPolicy.Name = "no"
	name := helperName(id)
	_ = p.removeContainer(ctx, e, name)
	if err := p.createContainer(ctx, e, name, cc); err != nil {
		return 0, err
	}
	defer func() { _ = p.removeContainer(context.WithoutCancel(ctx), e, name) }()
	path := "/containers/" + url.PathEscape(name)
	said, attachErr := attach(ctx, e, path, nil)
	if attachErr == nil {
		defer said.Close()
	}
	if err := p.startContainer(ctx, e, name); err != nil {
		return 0, mapErr(err)
	}
	size := make(chan int64, 1)
	if attachErr == nil {
		go func() { size <- copied(said) }()
	} else {
		size <- 0
	}
	var w struct {
		StatusCode int `json:"StatusCode"`
	}
	if err := e.do(ctx, http.MethodPost, path+"/wait", nil, nil, &w); err != nil {
		if errors.Is(err, errMissing) {
			// It began: not found would say that nothing was touched.
			return 0, devices.ErrUnavailable
		}
		return 0, mapErr(err)
	}
	if w.StatusCode != 0 {
		c.Log.Warn("volume copy failed", "device", id, "status", w.StatusCode)
		return 0, devices.ErrUnavailable
	}
	select {
	case n := <-size:
		return n, nil
	case <-time.After(sizeWait):
		return 0, nil
	}
}

// sizeWait is how long a finished copy waits for the engine to hand over what the copier said.
const sizeWait = 2 * time.Second

// copied reads what the copier says it did. Its size is only shown, so an answer that cannot be read counts as none.
func copied(said io.Reader) int64 {
	pr, pw := io.Pipe()
	defer pr.Close()
	go func() { _ = pw.CloseWithError(demux(pw, said)) }()
	var st volcopy.Stats
	if json.NewDecoder(io.LimitReader(pr, 4096)).Decode(&st) != nil {
		return 0
	}
	return max(st.Bytes, 0)
}

var _ devices.VolumeKeeper = (*Provider)(nil)

func (p *Provider) DataVolume(id string) string           { return dataVolume(id) }
func (p *Provider) SnapshotVolume(id, snap string) string { return snapVolume(id, snap) }

func (p *Provider) CreateSnapshot(ctx context.Context, id, name string, peer *uint32) (devices.Snapshot, error) {
	if !devices.ValidID(id) {
		return devices.Snapshot{}, devices.ErrNotFound
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	if err := p.stoppedDevice(ctx, e, id); err != nil {
		return devices.Snapshot{}, err
	}
	if err := p.whole(ctx, c, e, id); err != nil {
		return devices.Snapshot{}, err
	}
	s, err := p.emptySnapshot(ctx, e, id, name, peer)
	if err != nil {
		return devices.Snapshot{}, err
	}
	vol := snapVolume(id, s.ID)
	if s.Size, err = p.copyVolume(ctx, c, e, id, dataVolume(id), vol, false); err != nil {
		_ = p.removeVolume(context.WithoutCancel(ctx), e, vol)
		return devices.Snapshot{}, err
	}
	return s, nil
}

func (p *Provider) EmptySnapshot(ctx context.Context, id, name string, peer *uint32) (devices.Snapshot, error) {
	if !devices.ValidID(id) {
		return devices.Snapshot{}, devices.ErrNotFound
	}
	defer p.lock(id)()
	_, e := p.config(ctx)
	if _, err := p.inspect(ctx, e, androidName(id)); err != nil {
		return devices.Snapshot{}, err
	}
	return p.emptySnapshot(ctx, e, id, name, peer)
}

func (p *Provider) emptySnapshot(ctx context.Context, e *engine, id, name string, peer *uint32) (devices.Snapshot, error) {
	if !devices.ValidSnapshotName(name) {
		return devices.Snapshot{}, devices.ErrInvalid
	}
	existing, err := p.snapshots(ctx, e, id)
	if err != nil {
		return devices.Snapshot{}, err
	}
	if len(existing) >= maxSnapshots {
		return devices.Snapshot{}, devices.ErrLimit
	}
	s := devices.Snapshot{ID: randomID("s"), DeviceID: id, Name: name, Created: p.now().UTC().Truncate(time.Second), Peer: peer}
	labels := map[string]string{labelDevice: id, labelRole: roleSnapshot, labelSnapshot: name, labelCreated: s.Created.Format(time.RFC3339)}
	if peer != nil {
		labels[labelPeer] = strconv.FormatUint(uint64(*peer), 10)
	}
	return s, p.createVolume(ctx, e, snapVolume(id, s.ID), labels)
}

func (p *Provider) ListSnapshots(ctx context.Context, id string) ([]devices.Snapshot, error) {
	if !devices.ValidID(id) {
		return nil, devices.ErrNotFound
	}
	_, e := p.config(ctx)
	if _, err := p.inspect(ctx, e, androidName(id)); err != nil {
		return nil, err
	}
	return p.snapshots(ctx, e, id)
}

func (p *Provider) findSnapshot(ctx context.Context, e *engine, id, snap string) error {
	if !devices.ValidID(snap) {
		return devices.ErrNotFound
	}
	list, err := p.snapshots(ctx, e, id)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(list, func(s devices.Snapshot) bool { return s.ID == snap }) {
		return devices.ErrNotFound
	}
	return nil
}

func (p *Provider) RestoreSnapshot(ctx context.Context, id, snap string) error {
	if !devices.ValidID(id) {
		return devices.ErrNotFound
	}
	defer p.lock(id)()
	c, e := p.config(ctx)
	if _, err := p.inspect(ctx, e, androidName(id)); err != nil {
		return err
	}
	if err := p.findSnapshot(ctx, e, id, snap); err != nil {
		return err
	}
	if err := p.stoppedDevice(ctx, e, id); err != nil {
		return err
	}
	if err := p.dropTaker(ctx, c, e, id); err != nil {
		return err
	}
	if _, err := p.copyVolume(ctx, c, e, id, snapVolume(id, snap), dataVolume(id), true); err != nil {
		return err
	}
	if m, err := p.markOf(ctx, c, e, id); err != nil || m.Half {
		if err := p.keepWhole(ctx, e, id, devices.Mark{}); err != nil {
			return err
		}
	}
	return p.dropHalf(ctx, c, e, id)
}

func (p *Provider) DeleteSnapshot(ctx context.Context, id, snap string) error {
	if !devices.ValidID(id) {
		return devices.ErrNotFound
	}
	defer p.lock(id)()
	_, e := p.config(ctx)
	if _, err := p.inspect(ctx, e, androidName(id)); err != nil {
		return err
	}
	if err := p.findSnapshot(ctx, e, id, snap); err != nil {
		return err
	}
	// A copy a server that ended left running still holds the volume.
	_ = p.removeContainer(ctx, e, helperName(id))
	return p.removeVolume(ctx, e, snapVolume(id, snap))
}

// subscribeWait is how long Events waits for its first subscription, so that what happens next is not missed.
const subscribeWait = 2 * time.Second

func (p *Provider) Events(ctx context.Context) (<-chan devices.Event, error) {
	ch := make(chan devices.Event, 64)
	tried := make(chan struct{})
	go func() {
		defer close(ch)
		first := sync.OnceFunc(func() { close(tried) })
		defer first()
		backoff := time.Second
		for ctx.Err() == nil {
			_, e := p.config(ctx)
			q := filters(map[string][]string{"type": {"container"}, "label": {labelDevice}})
			err := e.stream(ctx, http.MethodGet, "/events", q, first, func(line []byte) error {
				backoff = time.Second
				ev, ok := decodeEvent(line)
				if ok {
					select {
					case ch <- ev:
					default:
					}
				}
				return nil
			})
			first()
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				backoff = max(backoff, 2*time.Second)
			}
			t := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
			backoff = min(backoff*2, 30*time.Second)
		}
	}()
	select {
	case <-tried:
	case <-ctx.Done():
	case <-time.After(subscribeWait):
	}
	return ch, nil
}

func decodeEvent(line []byte) (devices.Event, bool) {
	var m struct {
		Action string `json:"Action"`
		Actor  struct {
			Attributes map[string]string `json:"Attributes"`
		} `json:"Actor"`
	}
	if json.Unmarshal(line, &m) != nil {
		return devices.Event{}, false
	}
	id := m.Actor.Attributes[labelDevice]
	role := m.Actor.Attributes[labelRole]
	if !devices.ValidID(id) || (role != roleAndroid && role != roleSidecar) {
		return devices.Event{}, false
	}
	switch m.Action {
	case "start", "restart":
		if role == roleSidecar {
			return devices.Event{DeviceID: id, State: devices.Running}, true
		}
		return devices.Event{DeviceID: id, State: devices.Starting}, true
	case "die", "stop", "kill", "oom":
		if role == roleAndroid {
			return devices.Event{DeviceID: id, State: devices.Stopped}, true
		}
		return devices.Event{DeviceID: id, State: devices.Starting}, true
	case "destroy":
		if role == roleAndroid {
			return devices.Event{DeviceID: id, State: devices.Missing}, true
		}
	}
	return devices.Event{}, false
}
