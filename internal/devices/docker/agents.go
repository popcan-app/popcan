package docker

import (
	"archive/tar"
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/devices"
)

const (
	AgentsNetwork = "popcan-agents"

	labelAgent      = "app.popcan.agent"
	labelAgentRole  = "app.popcan.agent.role"
	labelAgentStamp = "app.popcan.agent.stamp"
	labelAgentOwner = "app.popcan.agent.owner"

	agentPids   = 512
	agentCPUs   = 2_000_000_000
	shellCPUs   = 1_000_000_000
	shellOOMAdj = 500
	// agentFile is the largest file a CLI with a workspace may write.
	agentFile = 256 << 20
)

// Agents runs the containers of external agents. They never touch the devices' networks.
type Agents struct {
	p     *Provider
	owner string
}

// NewAgents takes the name of this server for good, as NewRunners does: servers that share an engine leave each other's
// containers alone.
func NewAgents(owner string, cfg func(context.Context) Config) *Agents {
	return &Agents{owner: owner, p: New(func(ctx context.Context) Config {
		c := cfg(ctx)
		c.Network, c.Uplink = AgentsNetwork, AgentsNetwork
		return c
	}, time.Now)}
}

func (a *Agents) Addr(ctx context.Context) (netip.Addr, error) {
	c, e := a.p.config(ctx)
	if err := a.network(ctx, c, e); err != nil {
		return netip.Addr{}, err
	}
	return a.p.serverAddr(ctx, c, e)
}

// network is internal: no route to the host's LAN or the internet. When the server is a container too, the
// bridge gets no address on the host at all, on engines that know the isolated mode.
func (a *Agents) network(ctx context.Context, c Config, e *engine) error {
	err := e.do(ctx, http.MethodGet, "/networks/"+url.PathEscape(c.Network), nil, nil, nil)
	if !errors.Is(err, errMissing) {
		return mapErr(err)
	}
	labels := map[string]string{labelAgent: "network"}
	if err = e.createInternal(ctx, c.Network, labels); !errors.Is(err, errMissing) {
		return mapErr(err)
	}
	body := map[string]any{"Name": c.Network, "Driver": "bridge", "Internal": true, "Labels": labels}
	if c.Self != "" {
		body["Options"] = map[string]string{"com.docker.network.bridge.gateway_mode_ipv4": "isolated"}
		if err = e.do(ctx, http.MethodPost, "/networks/create", nil, body, nil); err == nil || errors.Is(err, errConflict) {
			return nil
		}
		delete(body, "Options")
	}
	if err = e.do(ctx, http.MethodPost, "/networks/create", nil, body, nil); errors.Is(err, errConflict) {
		return nil
	}
	return mapErr(err)
}

func agentConfig(c agentcli.Container, owner, network string, hostRAM int64) containerConfig {
	cc := containerConfig{
		Image: c.Image, Cmd: c.Cmd, User: c.User, WorkingDir: cmp.Or(c.Dir, "/tmp"),
		Labels: map[string]string{labelAgent: c.Agent, labelAgentRole: string(c.Role), labelAgentOwner: owner}, OpenStdin: c.Input != nil, StdinOnce: c.Input != nil,
	}
	if c.Stamp != "" {
		cc.Labels[labelAgentStamp] = c.Stamp
	}
	for _, k := range slices.Sorted(maps.Keys(c.Env)) {
		cc.Env = append(cc.Env, k+"="+c.Env[k])
	}
	hc := &cc.HostConfig
	hc.NetworkMode = network
	hc.CapDrop = []string{"ALL"}
	hc.SecurityOpt = []string{"no-new-privileges"}
	hc.ReadonlyRootfs = true
	memory, tmp := agentLimits(hostRAM)
	hc.Tmpfs = map[string]string{"/tmp": tmp}
	hc.PidsLimit = agentPids
	hc.Memory = memory
	hc.MemorySwap = hc.Memory
	hc.NanoCpus = agentCPUs
	if c.Role == agentcli.RoleShell {
		memory, tmp = shellLimits(hostRAM)
		hc.Tmpfs["/tmp"] = tmp
		hc.Memory, hc.MemorySwap, hc.NanoCpus, hc.OomScoreAdj = memory, memory, shellCPUs, shellOOMAdj
	}
	hc.Init = true
	hc.LogConfig = &logConfig{Type: "none"}
	hc.RestartPolicy.Name = "no"
	if c.Program != "" {
		hc.Mounts = append(hc.Mounts, mount{Type: "volume", Source: c.Program, Target: c.ProgramPath, ReadOnly: !c.ProgramWritable})
	}
	if c.Home != "" {
		hc.Mounts = append(hc.Mounts, mount{Type: "volume", Source: c.Home, Target: c.HomePath})
	}
	if len(c.Files) > 0 {
		hc.Mounts = append(hc.Mounts, mount{Type: "volume", Target: agentcli.InputDir})
	}
	if c.Workspace != nil {
		hc.Mounts = append(hc.Mounts, mount{Type: "volume", Target: agentcli.WorkspaceDir})
		hc.Ulimits = []ulimit{{Name: "fsize", Soft: agentFile, Hard: agentFile}}
	}
	for _, dir := range c.Empty {
		hc.Mounts = append(hc.Mounts, mount{Type: "volume", Target: dir})
	}
	return cc
}

func filesArchive(files map[string][]byte) []byte {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o444, Size: int64(len(files[name])), ModTime: time.Unix(0, 0)})
		_, _ = tw.Write(files[name])
	}
	_ = tw.Close()
	return buf.Bytes()
}

func (a *Agents) create(ctx context.Context, c agentcli.Container) (*engine, error) {
	if !validImageRef(c.Image) {
		return nil, devices.ErrInvalid
	}
	conf, e := a.p.config(ctx)
	if err := a.p.ensureImage(ctx, e, c.Image); err != nil {
		return nil, err
	}
	for _, v := range []string{c.Program, c.Home} {
		if v == "" {
			continue
		}
		if err := a.p.createVolume(ctx, e, v, map[string]string{labelAgent: c.Agent, labelAgentOwner: a.owner}); err != nil {
			return nil, err
		}
	}
	if err := a.p.removeContainer(ctx, e, c.Name); err != nil {
		return nil, err
	}
	if err := a.p.createContainer(ctx, e, c.Name, agentConfig(c, a.owner, conf.Network, e.hostMemory(ctx))); err != nil {
		return nil, err
	}
	err := own(ctx, e, c)
	if err == nil && len(c.Files) > 0 {
		err = fill(ctx, e, c.Name, agentcli.InputDir, filesArchive(c.Files))
	}
	if err == nil && c.Workspace != nil {
		err = fill(ctx, e, c.Name, agentcli.WorkspaceDir, c.Workspace)
	}
	if err != nil {
		a.drop(ctx, e, c.Name)
		return nil, mapErr(err)
	}
	return e, nil
}

// own gives the container's own volumes to their owner. Docker makes them root's or as the image has them and skips an
// entry for the folder itself; Podman gives an empty one to the container's user.
func own(ctx context.Context, e *engine, c agentcli.Container) error {
	owners := map[string]string{}
	if len(c.Files) > 0 {
		owners[agentcli.InputDir] = ""
	}
	if c.Workspace != nil {
		owners[agentcli.WorkspaceDir] = c.Owner
	}
	for _, dir := range c.Empty {
		owners[dir] = c.Owner
	}
	for _, dir := range slices.Sorted(maps.Keys(owners)) {
		if err := fill(ctx, e, c.Name, dir, folderOf(owners[dir])); err != nil {
			return err
		}
	}
	return nil
}

func folderOf(owner string) []byte {
	u, g, _ := strings.Cut(owner, ":")
	uid, _ := strconv.Atoi(u)
	gid, _ := strconv.Atoi(g)
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: "./", Mode: 0o755, Uid: uid, Gid: gid, ModTime: time.Unix(0, 0)})
	_ = tw.Close()
	return buf.Bytes()
}

func fill(ctx context.Context, e *engine, name, dir string, files []byte) error {
	return e.doRaw(ctx, http.MethodPut, "/containers/"+url.PathEscape(name)+"/archive", url.Values{"path": {dir}}, files, "application/x-tar")
}

func workspaceOf(ctx context.Context, e *engine, name string, read func(files io.Reader) error) error {
	res, err := e.request(ctx, http.MethodGet, "/containers/"+url.PathEscape(name)+"/archive", url.Values{"path": {agentcli.WorkspaceDir}}, nil, "")
	if err != nil {
		return mapErr(err)
	}
	defer func() { _ = res.Body.Close() }()
	return read(res.Body)
}

// Exchange pauses the container, so nothing it writes meanwhile gets lost between the two copies.
func (a *Agents) Exchange(ctx context.Context, name string, swap func(files io.Reader) ([]byte, error)) error {
	_, e := a.p.config(ctx)
	path := "/containers/" + url.PathEscape(name)
	if err := e.do(ctx, http.MethodPost, path+"/pause", nil, nil, nil); err != nil {
		return mapErr(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		_ = e.do(ctx, http.MethodPost, path+"/unpause", nil, nil, nil)
	}()
	var back []byte
	if err := workspaceOf(ctx, e, name, func(files io.Reader) (err error) {
		back, err = swap(files)
		return err
	}); err != nil || len(back) == 0 {
		return err
	}
	return mapErr(fill(ctx, e, name, agentcli.WorkspaceDir, back))
}

// collect stops the container and hands its files over.
func (a *Agents) collect(ctx context.Context, e *engine, c agentcli.Container) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	path := "/containers/" + url.PathEscape(c.Name)
	if e.do(ctx, http.MethodPost, path+"/kill", nil, nil, nil) != nil {
		_ = e.do(ctx, http.MethodPost, path+"/unpause", nil, nil, nil)
		_ = e.do(ctx, http.MethodPost, path+"/kill", nil, nil, nil)
	}
	_ = e.do(ctx, http.MethodPost, path+"/wait", nil, nil, nil)
	given := false
	_ = workspaceOf(ctx, e, c.Name, func(files io.Reader) error {
		given = true
		c.After(files)
		return nil
	})
	if !given {
		c.After(strings.NewReader(""))
	}
}

func (a *Agents) drop(ctx context.Context, e *engine, name string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	_ = a.p.removeContainer(ctx, e, name)
}

func (a *Agents) Keep(ctx context.Context, c agentcli.Container) error {
	e, err := a.create(ctx, c)
	if err != nil {
		return err
	}
	return mapErr(a.p.startContainer(ctx, e, c.Name))
}

func (a *Agents) Stamp(ctx context.Context, name string) (string, error) {
	_, e := a.p.config(ctx)
	ci, err := a.p.inspect(ctx, e, name)
	if errors.Is(err, devices.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return ci.Config.Labels[labelAgentStamp], nil
}

func (a *Agents) Run(ctx context.Context, c agentcli.Container, out io.Writer) (int, error) {
	e, err := a.create(ctx, c)
	if err != nil {
		return 0, err
	}
	defer a.drop(ctx, e, c.Name)
	started := false
	defer func() {
		if started && c.After != nil {
			a.collect(ctx, e, c)
		}
	}()
	path := "/containers/" + url.PathEscape(c.Name)
	body, err := attach(ctx, e, path, c.Input)
	if err != nil {
		return 0, mapErr(err)
	}
	defer body.Close()
	if err := a.p.startContainer(ctx, e, c.Name); err != nil {
		return 0, mapErr(err)
	}
	started = true
	if err := demux(out, body); err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, devices.ErrUnavailable
	}
	var w struct {
		StatusCode int `json:"StatusCode"`
	}
	if err := e.do(ctx, http.MethodPost, path+"/wait", nil, nil, &w); err != nil {
		return 0, mapErr(err)
	}
	return w.StatusCode, nil
}

func attach(ctx context.Context, e *engine, path string, in io.Reader) (io.ReadCloser, error) {
	q := url.Values{"stream": {"1"}, "stdout": {"1"}}
	if in == nil {
		res, err := e.request(ctx, http.MethodPost, path+"/attach", q, nil, "")
		if err != nil {
			return nil, err
		}
		return res.Body, nil
	}
	q.Set("stdin", "1")
	rw, err := e.duplex(ctx, path+"/attach", q)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = rw.Close() })
	go func() { _, _ = io.Copy(rw, in) }()
	return closer{rw, func() error { stop(); return rw.Close() }}, nil
}

type closer struct {
	io.Reader
	close func() error
}

func (c closer) Close() error { return c.close() }

// demux copies the standard output out of Docker's multiplexed stream.
func demux(out io.Writer, in io.Reader) error {
	var head [8]byte
	for {
		if _, err := io.ReadFull(in, head[:]); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		dst := out
		if head[0] != 1 {
			dst = io.Discard
		}
		if _, err := io.CopyN(dst, in, int64(binary.BigEndian.Uint32(head[4:]))); err != nil {
			return err
		}
	}
}

// Exec throws the command's output away inside the container, so nothing it prints reaches the server.
func (a *Agents) Exec(ctx context.Context, name string, argv []string) (int, error) {
	return a.exec(ctx, name, map[string]any{"AttachStdout": true, "Cmd": append([]string{"sh", "-c", `exec "$@" >/dev/null 2>&1 </dev/null`, "sh"}, argv...)}, io.Discard)
}

func (a *Agents) Output(ctx context.Context, name string, x agentcli.Exec, out io.Writer) (int, error) {
	return a.exec(ctx, name, map[string]any{"AttachStdout": true, "User": x.User, "Cmd": x.Argv}, out)
}

func (a *Agents) Fill(ctx context.Context, name, dir string, files io.Reader) error {
	_, e := a.p.config(ctx)
	res, err := e.request(ctx, http.MethodPut, "/containers/"+url.PathEscape(name)+"/archive", url.Values{"path": {dir}}, files, "application/x-tar")
	if err != nil {
		return mapErr(err)
	}
	return res.Body.Close()
}

func (a *Agents) exec(ctx context.Context, name string, body map[string]any, out io.Writer) (int, error) {
	_, e := a.p.config(ctx)
	var x struct {
		ID string `json:"Id"`
	}
	if err := e.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(name)+"/exec", nil, body, &x); err != nil {
		return 0, mapErr(err)
	}
	res, err := e.request(ctx, http.MethodPost, "/exec/"+url.PathEscape(x.ID)+"/start", nil, bytes.NewReader([]byte(`{"Detach":false}`)), "application/json")
	if err != nil {
		return 0, mapErr(err)
	}
	err = demux(out, res.Body)
	_ = res.Body.Close()
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, mapErr(err)
	}
	var st struct {
		Running  bool `json:"Running"`
		ExitCode int  `json:"ExitCode"`
	}
	if err := e.do(ctx, http.MethodGet, "/exec/"+url.PathEscape(x.ID)+"/json", nil, nil, &st); err != nil {
		return 0, mapErr(err)
	}
	if st.Running {
		return 0, devices.ErrUnavailable
	}
	return st.ExitCode, nil
}

func (a *Agents) Remove(ctx context.Context, name string) error {
	_, e := a.p.config(ctx)
	return a.p.removeContainer(ctx, e, name)
}

func (a *Agents) RemoveVolume(ctx context.Context, name string) error {
	_, e := a.p.config(ctx)
	return a.p.removeVolume(ctx, e, name)
}

// mine spares what another server on this engine made. What carries no owner was made before owners were written down: only
// the owner's own "remove everything" takes it.
func (a *Agents) mine(labels map[string]string, unnamed bool) bool {
	by := labels[labelAgentOwner]
	return by == a.owner || by == "" && unnamed
}

func (a *Agents) Sweep(ctx context.Context, roles ...agentcli.Role) error {
	c, e := a.p.config(ctx)
	var found []struct {
		ID     string            `json:"Id"`
		Labels map[string]string `json:"Labels"`
	}
	labelled := func() url.Values { return filters(map[string][]string{"label": {labelAgent}}) }
	if err := e.do(ctx, http.MethodGet, "/containers/json", mergeQ(labelled(), url.Values{"all": {"1"}}), nil, &found); err != nil {
		return mapErr(err)
	}
	var errs []error
	for _, x := range found {
		if !a.mine(x.Labels, len(roles) == 0) {
			continue
		}
		if len(roles) == 0 || slices.Contains(roles, agentcli.Role(x.Labels[labelAgentRole])) {
			errs = append(errs, a.p.removeContainer(ctx, e, x.ID))
		}
	}
	if len(roles) > 0 {
		return errors.Join(errs...)
	}
	var vols struct{ Volumes []volumeInfo }
	if err := e.do(ctx, http.MethodGet, "/volumes", labelled(), nil, &vols); err != nil {
		return errors.Join(append(errs, mapErr(err))...)
	}
	for _, v := range vols.Volumes {
		if !a.mine(v.Labels, true) {
			continue
		}
		errs = append(errs, a.p.removeVolume(ctx, e, v.Name))
	}
	if c.Self != "" {
		_ = e.do(ctx, http.MethodPost, "/networks/"+url.PathEscape(c.Network)+"/disconnect", nil, map[string]any{"Container": c.Self, "Force": true}, nil)
	}
	_ = e.do(ctx, http.MethodDelete, "/networks/"+url.PathEscape(c.Network), nil, nil, nil)
	return errors.Join(errs...)
}

var _ agentcli.Runtime = (*Agents)(nil)
