package podman

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	labelApp     = "app.popcan.server-app"
	labelMark    = labelApp + ".mark"
	labelService = labelApp + ".service"
	labelRole    = labelApp + ".role"
	labelCheck   = labelApp + ".check"

	roleService = "service"
	rolePipe    = "pipe"
	roleHelper  = "helper"
	roleLink    = "link"

	pipeDir = "/run/popcan"

	checkEvery   = 30 * time.Second
	checkTimeout = 30 * time.Second
)

// closed are the networks no app reaches. The fence of the machine refuses them too, but only here one app can be told
// from another.
var closed = []string{
	"10.0.0.0/8", "100.64.0.0/10", "169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16",
	"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
}

type namespace struct {
	Mode  string `json:"nsmode"`
	Value string `json:"value,omitempty"`
}

type mount struct {
	Destination string   `json:"destination"`
	Type        string   `json:"type"`
	Source      string   `json:"source"`
	Options     []string `json:"options"`
}

type imageMount struct {
	Source      string
	Destination string
}

type volume struct {
	Name string
	Dest string
}

type secretMount struct {
	Source string
	Target string
	UID    uint32
	GID    uint32
	Mode   uint32
}

type rlimit struct {
	Type string `json:"type"`
	Hard uint64 `json:"hard"`
	Soft uint64 `json:"soft"`
}

type memoryLimit struct {
	Limit int64 `json:"limit"`
	Swap  int64 `json:"swap"`
}

type cpuLimit struct {
	Quota  int64  `json:"quota"`
	Period uint64 `json:"period"`
}

type pidsLimit struct {
	Limit int64 `json:"limit"`
}

type limits struct {
	Memory  memoryLimit       `json:"memory"`
	CPU     *cpuLimit         `json:"cpu,omitempty"`
	Pids    pidsLimit         `json:"pids"`
	Unified map[string]string `json:"unified,omitempty"`
}

type healthConfig struct {
	Test        []string
	Interval    time.Duration
	Timeout     time.Duration
	StartPeriod time.Duration
	Retries     int
}

type logConfig struct {
	Driver string `json:"driver"`
	Size   int64  `json:"size"`
}

type joined struct {
	Aliases []string `json:"aliases,omitempty"`
}

// container is what of Podman's own form is used here.
type container struct {
	Name       string            `json:"name"`
	Image      string            `json:"image"`
	Entrypoint []string          `json:"entrypoint,omitempty"`
	Command    []string          `json:"command,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	SecretEnv  map[string]string `json:"secret_env,omitempty"`
	Labels     map[string]string `json:"labels"`
	User       string            `json:"user,omitempty"`
	Groups     []string          `json:"groups,omitempty"`
	WorkDir    string            `json:"work_dir,omitempty"`
	MakeDir    bool              `json:"create_working_dir,omitempty"`
	Terminal   bool              `json:"terminal,omitempty"`
	Stdin      bool              `json:"stdin,omitempty"`
	ReadOnly   bool              `json:"read_only_filesystem,omitempty"`
	Locked     bool              `json:"no_new_privileges,omitempty"`
	CapAdd     []string          `json:"cap_add,omitempty"`
	CapDrop    []string          `json:"cap_drop,omitempty"`
	Init       bool              `json:"init,omitempty"`
	Hostname   string            `json:"hostname,omitempty"`
	Hosts      []string          `json:"hostadd,omitempty"`
	NetNS      *namespace        `json:"netns,omitempty"`
	PidNS      *namespace        `json:"pidns,omitempty"`
	Networks   map[string]joined `json:"networks,omitempty"`
	Mounts     []mount           `json:"mounts,omitempty"`
	Images     []imageMount      `json:"image_volumes,omitempty"`
	Volumes    []volume          `json:"volumes,omitempty"`
	Declared   string            `json:"image_volume_mode,omitempty"`
	Secrets    []secretMount     `json:"secrets,omitempty"`
	Limits     limits            `json:"resource_limits"`
	Shm        int64             `json:"shm_size,omitempty"`
	Rlimits    []rlimit          `json:"r_limits,omitempty"`
	Signal     int               `json:"stop_signal,omitempty"`
	Grace      uint              `json:"stop_timeout"`
	Restart    string            `json:"restart_policy"`
	Health     *healthConfig     `json:"healthconfig,omitempty"`
	Log        logConfig         `json:"log_configuration"`
	Sysctl     map[string]string `json:"sysctl,omitempty"`
}

func bind(from, to string, readOnly bool) mount {
	o := []string{"rbind", "rprivate", "nosuid", "nodev", "rw"}
	if readOnly {
		o[4] = "ro"
	}
	return mount{Destination: to, Type: "bind", Source: from, Options: o}
}

// box is a container of Popcan's own program.
func box(name, image, role string, memory int64) container {
	return container{
		Name: name, Image: image, Entrypoint: []string{program}, User: "0:0", Labels: map[string]string{labelRole: role},
		ReadOnly: true, Locked: true, CapDrop: []string{"ALL"}, Restart: "no", Grace: 2, Declared: "ignore",
		Limits: limits{Memory: memoryLimit{memory, memory}, Pids: pidsLimit{64}}, Log: logConfig{"k8s-file", 1 << 20},
	}
}

func at(name, call string) string {
	return "/libpod/containers/" + url.PathEscape(name) + "/" + call
}

func prefix(app string) string            { return "popcan-app-" + app }
func named(app, mark, what string) string { return prefix(app) + "-" + mark + "-" + what }

// networks are the open and the closed one of an app. No name of an app has a dot, so none is another app's.
func networks(app string) [2]string { return [2]string{prefix(app), prefix(app) + ".closed"} }

func network(p spec.Plan) string {
	if p.Network.Exit == spec.Direct {
		return networks(p.App)[0]
	}
	return networks(p.App)[1]
}

// mark tells one set of containers from the next: the plan with the places it keeps, the values of its secrets, those
// Popcan gives it, the address where it holds it and the disk its folders lie on.
func mark(salt, hash string, s run.Slot) string {
	h := hmac.New(sha256.New, []byte(salt))
	h.Write([]byte(hash))
	if s.Plan.OneSignIn != nil && s.Plan.OneSignIn.Use {
		h.Write([]byte("\x00signin"))
	}
	for _, way := range s.Plan.Opens {
		h.Write([]byte("\x00opens " + way))
	}
	for _, f := range s.Plan.Folders {
		if _, _, ok := spec.KeptPlace(f.Name); ok {
			h.Write([]byte("\x00" + f.Name))
		}
	}
	for _, x := range s.Plan.Secrets {
		v := sha256.Sum256([]byte(s.Secrets[x.Ref]))
		h.Write([]byte(x.Ref + "\x00"))
		h.Write(v[:])
	}
	for _, name := range s.Plan.Given() {
		v := sha256.Sum256([]byte(s.Given[name]))
		h.Write([]byte("\x00" + name + "\x00"))
		h.Write(v[:])
	}
	if s.Plan.HoldsAddress() {
		h.Write([]byte("\x00" + s.Address))
	}
	if s.Seat != "" {
		h.Write([]byte("\x00seat " + s.Seat))
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

func fillAll(ts []spec.Text, s run.Slot) []string {
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, s.Fill(t))
	}
	return out
}

type imageConfig struct {
	ID     string `json:"Id"`
	Config struct {
		User        string
		Entrypoint  []string
		Cmd         []string
		Healthcheck *healthConfig
		Volumes     map[string]struct{}
	}
}

func (r *Runtime) image(ctx context.Context, i spec.Image) (imageConfig, error) {
	var c imageConfig
	err := r.e.Do(ctx, http.MethodGet, "/images/"+url.PathEscape(i.Source+"@"+i.Digest)+"/json", nil, nil, &c)
	if errors.Is(err, engine.ErrMissing) {
		return c, run.ErrMissing
	}
	return c, r.mapErr("image", err)
}

// words are the program and its arguments, as Docker joins them: an empty command is that of the image, an empty entrypoint
// is none and leaves the command of the image.
func words(x spec.Service, i imageConfig, s run.Slot) []string {
	entry, cmd := i.Config.Entrypoint, i.Config.Cmd
	if x.Entrypoint != nil {
		entry = fillAll(x.Entrypoint, s)
	}
	if len(x.Entrypoint) > 0 {
		cmd = nil
	}
	if len(x.Command) > 0 {
		cmd = fillAll(x.Command, s)
	}
	return slices.Concat(entry, cmd)
}

func health(x spec.Service, i imageConfig, s run.Slot) *healthConfig {
	c := i.Config.Healthcheck
	if h := x.Health; h != nil {
		if h.Off {
			return nil
		}
		n := healthConfig{}
		if c != nil {
			n = *c
		}
		if h.Test != nil {
			n.Test = fillAll(h.Test, s)
		}
		n.Interval, n.Timeout = or(h.Interval, n.Interval), or(h.Timeout, n.Timeout)
		n.StartPeriod, n.Retries = or(h.StartPeriod, n.StartPeriod), or(h.Retries, n.Retries)
		c = &n
	}
	if c == nil || len(c.Test) == 0 || c.Test[0] == "NONE" {
		return nil
	}
	n := *c
	n.Interval, n.Timeout, n.Retries = or(n.Interval, checkEvery), or(n.Timeout, checkTimeout), or(n.Retries, 3)
	return &n
}

func or[T comparable](a, b T) T {
	var zero T
	if a == zero {
		return b
	}
	return a
}

var signals = map[string]int{
	"HUP": 1, "INT": 2, "QUIT": 3, "ABRT": 6, "KILL": 9, "USR1": 10, "USR2": 12, "ALRM": 14, "TERM": 15, "CONT": 18, "STOP": 19, "WINCH": 28, "PWR": 30, "RTMIN": 34, "RTMAX": 64,
}

func signal(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	name := strings.TrimPrefix(s, "SIG")
	if i := strings.IndexAny(name, "+-"); i > 0 {
		n, _ := strconv.Atoi(name[i:])
		if base := signals[name[:i]]; base != 0 {
			return base + n
		}
		return 0
	}
	return signals[name]
}

// service is the container of one service. What holds a secret or the address goes through Podman's own store of them, except words of
// a command, where everybody in the container sees them anyway.
func (r *Runtime) service(g ground, s run.Slot, m string, x spec.Service, i imageConfig, secret func(value string) string) container {
	c := container{
		Name: named(s.Plan.App, m, x.Name), Image: i.ID, Entrypoint: words(x, i, s), Env: map[string]string{}, SecretEnv: map[string]string{},
		Labels: map[string]string{labelApp: s.Plan.App, labelMark: m, labelService: x.Name, labelRole: roleService},
		User:   x.User, Groups: x.Groups, WorkDir: x.WorkingDir, Terminal: x.TTY, Stdin: x.Stdin, ReadOnly: x.ReadOnly, Locked: x.Locked,
		CapDrop: x.DropCaps, Init: x.Init, Hostname: hostname(s.Plan.App, x.Name), NetNS: &namespace{Mode: "bridge"},
		Networks: map[string]joined{network(s.Plan): {Aliases: append([]string{x.Name}, x.Names...)}},
		Limits: limits{
			Memory: memoryLimit{x.Limits.Memory, x.Limits.MemoryAndSwap}, Pids: pidsLimit{x.Limits.Processes},
		},
		Shm: x.Limits.SharedMemory, Signal: signal(x.Stop.Signal), Grace: uint(or(x.Stop.Grace, 10*time.Second) / time.Second),
		Restart: "no", Health: health(x, i, s), Log: logConfig{"k8s-file", 1 << 20}, Declared: "ignore",
	}
	if n := x.Limits.MilliCPU; n > 0 {
		c.Limits.CPU = &cpuLimit{Quota: n * 100, Period: 100_000}
	}
	if n := x.Limits.Soft; n > 0 {
		c.Limits.Unified = map[string]string{"memory.high": strconv.FormatInt(n, 10)}
	}
	if n := x.Limits.OpenFiles; n > 0 {
		c.Rlimits = []rlimit{{"RLIMIT_NOFILE", uint64(n), uint64(or(x.Limits.OpenFilesFirst, n))}}
	}
	if c.Health != nil {
		c.Labels[labelCheck] = c.Health.Interval.String()
	}
	// Without it Podman writes ::1 for localhost too, where nothing listens: the containers have no IPv6.
	c.Hosts = []string{"localhost:127.0.0.1"}
	for _, h := range x.Hosts {
		c.Hosts = append(c.Hosts, h.Name+":"+h.Address)
	}
	for _, v := range x.Env {
		if plain, ok := v.Value.Plain(); ok {
			c.Env[v.Name] = plain
		} else {
			c.SecretEnv[v.Name] = secret(s.Fill(v.Value))
		}
	}
	for _, m := range x.Mounts {
		switch m.Kind {
		case spec.FromOwn:
			c.Mounts = append(c.Mounts, bind(join(g.data(s.Plan.App), m.Name), m.Target, m.ReadOnly))
		case spec.FromShared:
			c.Mounts = append(c.Mounts, bind(join(r.c.Folders+"/shared", m.Name), m.Target, m.ReadOnly))
		case spec.FromFiles:
			mounts, secrets := r.ownMounts(s, m, secret)
			c.Mounts, c.Secrets = append(c.Mounts, mounts...), append(c.Secrets, secrets...)
		case spec.FromMemory:
			o := []string{"rw", "nosuid", "nodev", "mode=1777"}
			if m.Size > 0 {
				o = append(o, "size="+strconv.FormatInt(m.Size, 10))
			}
			c.Mounts = append(c.Mounts, mount{Destination: m.Target, Type: "tmpfs", Source: "tmpfs", Options: o})
		case spec.FromConfig:
			for _, f := range s.Plan.Configs {
				if f.Name == m.Name {
					c.Secrets = append(c.Secrets, secretMount{Source: secret(or(s.Fill(f.Content), "\n")), Target: m.Target, Mode: 0o444})
				}
			}
		}
	}
	return c
}

// hostname has the app in it, because the engine makes it a name in every network of the container: with the service alone
// an app that is connected to another one could take the other's db for its own.
func hostname(app, service string) string {
	h := strings.Trim(strings.NewReplacer("_", "-", ".", "-").Replace(strings.ToLower(service)), "-")
	if h = spec.InnerName(or(h, "app"), app); len(h) > 64 {
		return ""
	}
	return h
}

func join(dir, name string) string {
	if name == "." {
		return dir
	}
	return dir + "/" + name
}

func (r *Runtime) pipe(p spec.Plan, m, image string) container {
	c := box(named(p.App, m, "-pipe"), image, rolePipe, pipeRoom(p))
	c.Labels[labelApp], c.Labels[labelMark] = p.App, m
	c.Entrypoint = []string{pipeProgram}
	c.NetNS, c.Networks = &namespace{Mode: "bridge"}, map[string]joined{network(p): {}}
	c.Limits.Pids.Limit = 128
	r.inwards(&c, p)
	if p.Web != nil {
		c.Command = append(c.Command, pipeDir+"/pipe")
		for _, w := range p.Webs() {
			c.Command = append(c.Command, target(w))
		}
		c.Mounts = append(c.Mounts, bind(r.c.Doors+"/"+p.App, pipeDir, false))
	}
	return c
}

func target(w spec.Web) string { return w.Service + ":" + strconv.Itoa(w.Port) }

func (r *Runtime) create(ctx context.Context, c container) error {
	err := r.e.Do(ctx, http.MethodPost, "/libpod/containers/create", nil, c, nil)
	return r.mapErr("create "+c.Name, err)
}

func (r *Runtime) act(ctx context.Context, name, call string, q url.Values) error {
	err := r.e.Do(ctx, http.MethodPost, at(name, call), q, nil, nil)
	if errors.Is(err, engine.ErrNotModified) {
		return nil
	}
	return r.mapErr(call+" "+name, err)
}

// drop removes a container of ours with the nameless volumes it has. That of an app goes with sweep, which keeps its data.
func (r *Runtime) drop(ctx context.Context, name string) error { return r.dropWith(ctx, name, true) }

func (r *Runtime) dropWith(ctx context.Context, name string, volumes bool) error {
	q := url.Values{"force": {"true"}, "volumes": {strconv.FormatBool(volumes)}, "timeout": {"2"}, "ignore": {"true"}}
	err := r.e.Do(ctx, http.MethodDelete, "/libpod/containers/"+url.PathEscape(name), q, nil, nil)
	if errors.Is(err, engine.ErrMissing) {
		return nil
	}
	return r.mapErr("drop", err)
}

func (r *Runtime) ensureNetwork(ctx context.Context, p spec.Plan) error {
	type route struct {
		Destination string `json:"destination"`
		Type        string `json:"route_type"`
	}
	body := map[string]any{
		"name": network(p), "driver": "bridge", "dns_enabled": true, "ipv6_enabled": false, "internal": p.Network.Exit != spec.Direct,
		"options": map[string]string{"isolate": "strict"}, "labels": map[string]string{labelApp: p.App},
	}
	if p.Network.Exit == spec.Direct {
		var routes []route
		for _, d := range closed {
			routes = append(routes, route{d, "unreachable"})
		}
		body["routes"] = routes
	}
	err := r.e.Do(ctx, http.MethodPost, "/libpod/networks/create", nil, body, nil)
	if errors.Is(err, engine.ErrConflict) {
		return nil
	}
	return r.mapErr("network", err)
}

// build makes everything a slot needs and starts nothing. What is there already stays.
func (r *Runtime) build(ctx context.Context, g ground, s run.Slot, m string, images []imageConfig, there map[string]found) error {
	p := s.Plan
	job, err := places(p, images)
	if err != nil {
		return err
	}
	var refs []string
	for i := range p.Services {
		refs = append(refs, images[i].ID)
	}
	image := ""
	if piped(p) {
		if image, err = r.helperImage(ctx); err != nil {
			return err
		}
	}
	if p.Web != nil {
		job.Door = p.App
	}
	if err := r.makeWays(p); err != nil {
		return err
	}
	if len(job.Make) > 0 || job.Door != "" {
		if _, err := r.folders(ctx, g, job, refs, 0); err != nil {
			return folderErr(err)
		}
	}
	if err := r.ensureNetwork(ctx, p); err != nil {
		return err
	}
	if err := r.putStartFills(ctx, s, m); err != nil {
		return err
	}
	for i, x := range p.Services {
		name := named(p.App, m, x.Name)
		if _, ok := there[name]; ok {
			continue
		}
		var values []string
		c := r.service(g, s, m, x, images[i], func(value string) string {
			values = append(values, value)
			return numbered(name, len(values))
		})
		for n, v := range values {
			if err := r.putSecret(ctx, numbered(name, n+1), p.App, m, v); err != nil {
				return err
			}
		}
		if err := r.create(ctx, c); err != nil {
			return err
		}
	}
	if c := r.pipe; piped(p) {
		if _, ok := there[named(p.App, m, "-pipe")]; !ok {
			return r.create(ctx, c(p, m, image))
		}
	}
	return nil
}

// places are the folders an app needs before it starts, and who may use the shared ones.
func places(p spec.Plan, images []imageConfig) (folders.Job, error) {
	job := folders.Job{Make: []folders.Folder{}}
	index := map[string]int{}
	for i, x := range p.Services {
		index[x.Name] = i
	}
	for _, f := range p.Folders {
		i, ok := index[f.From]
		if !ok && f.Kind == spec.Own {
			return job, run.ErrInvalid
		}
		job.Make = append(job.Make, folders.Folder{Shared: f.Kind == spec.Shared, Path: ownPath(p.App, f.Kind == spec.Shared, f.Name), Owner: folders.User{
			Name: or(f.User, images[i].Config.User), Image: i,
		}})
	}
	for _, name := range p.Wanted {
		job.Make = append(job.Make, folders.Folder{Shared: true, Path: name})
	}
	for i, x := range p.Services {
		for _, m := range x.Mounts {
			if m.Kind != spec.FromShared {
				continue
			}
			users := []string{or(x.User, images[i].Config.User)}
			for _, v := range x.Env {
				if id, ok := v.Value.Plain(); ok && v.Name == "PUID" && id != "" {
					users = append(users, id)
				}
			}
			for _, u := range users {
				job.Share = append(job.Share, folders.Share{Path: m.Name, Write: !m.ReadOnly, User: folders.User{Name: u, Image: i}})
			}
		}
	}
	return job, nil
}

// numbered is the name of the n-th secret of a container.
func numbered(name string, n int) string { return name + "-" + strconv.Itoa(n) }

func ownPath(app string, shared bool, name string) string {
	if shared {
		return name
	}
	return join(app, name)
}

func folderErr(err error) error {
	if errors.Is(err, folders.ErrAway) {
		return run.ErrAway
	}
	if errors.Is(err, folders.ErrLink) || errors.Is(err, folders.ErrUser) || errors.Is(err, folders.ErrOther) || errors.Is(err, folders.ErrJob) {
		return errors.Join(run.ErrFolder, err)
	}
	return err
}

func (r *Runtime) putSecret(ctx context.Context, name, app, m, value string) error {
	q := url.Values{"name": {name}, "replace": {"true"}, "labels": {`{"` + labelApp + `":"` + app + `","` + labelMark + `":"` + m + `"}`}}
	res, err := r.e.Request(ctx, http.MethodPost, "/libpod/secrets/create", q, bytes.NewReader([]byte(value)), "application/octet-stream")
	if err != nil {
		return r.mapErr("putsecret", err)
	}
	return res.Body.Close()
}

// sweep removes the containers and secrets of the app but those of the marks to keep.
func (r *Runtime) sweep(ctx context.Context, app string, there map[string]found, keep ...string) error {
	for name, c := range there {
		if c.Labels[labelApp] == app && !slices.Contains(keep, c.Labels[labelMark]) {
			gone := r.drop
			if c.Labels[labelRole] == roleService {
				gone = func(ctx context.Context, name string) error {
					return r.dropService(ctx, app, c.Labels[labelService], name)
				}
			}
			if err := gone(ctx, name); err != nil {
				return err
			}
		}
	}
	return r.dropSecrets(ctx, func(labels map[string]string) bool {
		return labels[labelApp] == app && !slices.Contains(keep, labels[labelMark])
	})
}

func (r *Runtime) dropSecrets(ctx context.Context, which func(labels map[string]string) bool) error {
	var secrets []struct {
		ID   string
		Spec struct {
			Name   string
			Labels map[string]string
		}
	}
	if err := r.e.Do(ctx, http.MethodGet, "/libpod/secrets/json", nil, nil, &secrets); err != nil {
		return r.mapErr("sweep", err)
	}
	for _, s := range secrets {
		if which(s.Spec.Labels) {
			if err := r.e.Do(ctx, http.MethodDelete, "/libpod/secrets/"+url.PathEscape(s.ID), nil, nil, nil); err != nil && !errors.Is(err, engine.ErrMissing) {
				return r.mapErr("sweep", err)
			}
		}
	}
	return nil
}
