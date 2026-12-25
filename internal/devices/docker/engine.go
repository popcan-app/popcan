package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

const (
	apiVersion   = "/v1.43"
	maxVersion   = 64
	maxJSON      = 4 << 20
	maxEventLine = 1 << 20
)

var (
	errMissing  = errors.New("docker: no such object")
	errConflict = errors.New("docker: conflict")
	errNotMod   = errors.New("docker: not modified")
)

type engineError struct {
	status  int
	message string
}

func (e *engineError) Error() string { return "docker: engine error" }

const libpodVersion = "/v4.0.0"

var probeTimeout = 10 * time.Second

var (
	defaultSocket = "/var/run/docker.sock"
	podmanSocket  = "/run/podman/podman.sock"
)

type engine struct {
	hc       *http.Client
	root     string
	mu       sync.Mutex
	version  string
	libpod   string
	memTotal int64
}

func newEngine(socket string) *engine {
	if strings.HasPrefix(socket, "http://") {
		return &engine{hc: &http.Client{Transport: &http.Transport{MaxIdleConns: 8, IdleConnTimeout: 30 * time.Second}}, root: strings.TrimRight(socket, "/")}
	}
	path := strings.TrimPrefix(socket, "unix://")
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			c, err := d.DialContext(ctx, "unix", path)
			if err != nil && path == defaultSocket && errors.Is(err, fs.ErrNotExist) {
				if pc, perr := d.DialContext(ctx, "unix", podmanSocket); perr == nil {
					return pc, nil
				}
			}
			return c, err
		},
		MaxIdleConns:    8,
		IdleConnTimeout: 30 * time.Second,
	}
	return &engine{hc: &http.Client{Transport: tr}, root: "http://docker"}
}

func (e *engine) base(ctx context.Context) (string, error) {
	e.mu.Lock()
	version := e.version
	e.mu.Unlock()
	if version != "" {
		return e.root + version, nil
	}
	pctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, e.root+"/version", nil)
	if err != nil {
		return "", devices.ErrInvalid
	}
	res, err := e.hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", devices.ErrUnavailable
	}
	defer res.Body.Close()
	var v struct {
		MinAPIVersion string
		Components    []struct{ Name string }
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, maxJSON)).Decode(&v) != nil {
		return "", devices.ErrUnavailable
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.version = negotiate(v.MinAPIVersion)
	for _, c := range v.Components {
		if c.Name == "Podman Engine" {
			e.libpod = libpodVersion
		}
	}
	return e.root + e.version, nil
}

func negotiate(minimum string) string {
	major, minor, ok := strings.Cut(minimum, ".")
	ma, err1 := strconv.Atoi(major)
	mi, err2 := strconv.Atoi(minor)
	if !ok || err1 != nil || err2 != nil || ma != 1 || mi <= 43 || mi > maxVersion {
		return apiVersion
	}
	return "/v1." + strconv.Itoa(mi)
}

func (e *engine) request(ctx context.Context, method, path string, q url.Values, body io.Reader, contentType string) (*http.Response, error) {
	base, err := e.base(ctx)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(path, "/libpod/") {
		e.mu.Lock()
		prefix := e.libpod
		e.mu.Unlock()
		if prefix == "" {
			return nil, errMissing
		}
		base = e.root + prefix
	}
	u := base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, devices.ErrInvalid
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return e.send(ctx, req)
}

// duplex starts a stream both sides write to. Closing it is the only way to end it: ctx is not watched any more.
func (e *engine) duplex(ctx context.Context, path string, q url.Values) (io.ReadWriteCloser, error) {
	base, err := e.base(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, devices.ErrInvalid
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "tcp")
	res, err := e.send(ctx, req)
	if err != nil {
		return nil, err
	}
	rw, ok := res.Body.(io.ReadWriteCloser)
	if !ok || res.StatusCode != http.StatusSwitchingProtocols {
		_ = res.Body.Close()
		return nil, devices.ErrUnavailable
	}
	return rw, nil
}

func (e *engine) send(ctx context.Context, req *http.Request) (*http.Response, error) {
	res, err := e.hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, devices.ErrUnavailable
	}
	if res.StatusCode >= 300 {
		defer res.Body.Close()
		var m struct {
			Message string `json:"message"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&m)
		switch res.StatusCode {
		case http.StatusNotModified:
			return nil, errNotMod
		case http.StatusNotFound:
			return nil, errMissing
		case http.StatusConflict:
			return nil, errConflict
		}
		return nil, &engineError{status: res.StatusCode, message: m.Message}
	}
	return res, nil
}

func (e *engine) do(ctx context.Context, method, path string, q url.Values, in, out any) error {
	var body io.Reader
	ct := ""
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return devices.ErrInvalid
		}
		body, ct = bytes.NewReader(b), "application/json"
	}
	res, err := e.request(ctx, method, path, q, body, ct)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, maxJSON))
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxJSON)).Decode(out); err != nil {
		return devices.ErrUnavailable
	}
	return nil
}

func (e *engine) createInternal(ctx context.Context, name string, labels map[string]string) error {
	body := map[string]any{"name": name, "driver": "bridge", "internal": true, "dns_enabled": false, "labels": labels}
	err := e.do(ctx, http.MethodPost, "/libpod/networks/create", nil, body, nil)
	if errors.Is(err, errConflict) {
		return nil
	}
	return err
}

func (e *engine) stream(ctx context.Context, method, path string, q url.Values, opened func(), each func(line []byte) error) error {
	res, err := e.request(ctx, method, path, q, nil, "")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if opened != nil {
		opened()
	}
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 64<<10), maxEventLine)
	for sc.Scan() {
		if err := each(sc.Bytes()); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if sc.Err() != nil {
		return devices.ErrUnavailable
	}
	return nil
}

func filters(kv map[string][]string) url.Values {
	b, _ := json.Marshal(kv)
	return url.Values{"filters": {string(b)}}
}

type mount struct {
	Type     string `json:"Type"`
	Source   string `json:"Source,omitempty"`
	Target   string `json:"Target"`
	ReadOnly bool   `json:"ReadOnly,omitempty"`
}

type deviceMapping struct {
	PathOnHost        string `json:"PathOnHost"`
	PathInContainer   string `json:"PathInContainer"`
	CgroupPermissions string `json:"CgroupPermissions"`
}

type hostConfig struct {
	NetworkMode       string            `json:"NetworkMode,omitempty"`
	CapDrop           []string          `json:"CapDrop,omitempty"`
	CapAdd            []string          `json:"CapAdd,omitempty"`
	SecurityOpt       []string          `json:"SecurityOpt,omitempty"`
	Devices           []deviceMapping   `json:"Devices,omitempty"`
	DeviceCgroupRules []string          `json:"DeviceCgroupRules,omitempty"`
	CgroupnsMode      string            `json:"CgroupnsMode,omitempty"`
	Mounts            []mount           `json:"Mounts,omitempty"`
	NanoCpus          int64             `json:"NanoCpus,omitempty"`
	Memory            int64             `json:"Memory,omitempty"`
	OomScoreAdj       int               `json:"OomScoreAdj,omitempty"`
	MemorySwap        int64             `json:"MemorySwap,omitempty"`
	PidsLimit         int64             `json:"PidsLimit,omitempty"`
	ReadonlyRootfs    bool              `json:"ReadonlyRootfs,omitempty"`
	Tmpfs             map[string]string `json:"Tmpfs,omitempty"`
	Init              bool              `json:"Init,omitempty"`
	AutoRemove        bool              `json:"AutoRemove,omitempty"`
	LogConfig         *logConfig        `json:"LogConfig,omitempty"`
	Ulimits           []ulimit          `json:"Ulimits,omitempty"`
	RestartPolicy     struct {
		Name string `json:"Name"`
	} `json:"RestartPolicy"`
}

type ulimit struct {
	Name string `json:"Name"`
	Soft int64  `json:"Soft"`
	Hard int64  `json:"Hard"`
}

type logConfig struct {
	Type   string            `json:"Type"`
	Config map[string]string `json:"Config,omitempty"`
}

func cappedLog() *logConfig {
	return &logConfig{Type: "json-file", Config: map[string]string{"max-size": "512k", "max-file": "2"}}
}

type containerConfig struct {
	Image       string            `json:"Image"`
	WorkingDir  string            `json:"WorkingDir,omitempty"`
	Cmd         []string          `json:"Cmd,omitempty"`
	Env         []string          `json:"Env,omitempty"`
	User        string            `json:"User,omitempty"`
	Labels      map[string]string `json:"Labels"`
	OpenStdin   bool              `json:"OpenStdin,omitempty"`
	StdinOnce   bool              `json:"StdinOnce,omitempty"`
	StopTimeout int               `json:"StopTimeout,omitempty"`
	HostConfig  hostConfig        `json:"HostConfig"`
}

type containerInfo struct {
	ID      string `json:"Id"`
	Name    string `json:"Name"`
	ImageID string `json:"Image"`
	State   struct {
		Status   string `json:"Status"`
		Running  bool   `json:"Running"`
		ExitCode int    `json:"ExitCode"`

		OOMKilled bool   `json:"OOMKilled"`
		Error     string `json:"Error"`
	} `json:"State"`
	Config struct {
		Image  string            `json:"Image"`
		Env    []string          `json:"Env"`
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
	HostConfig struct {
		NanoCpus  int64 `json:"NanoCpus"`
		Memory    int64 `json:"Memory"`
		PidsLimit int64 `json:"PidsLimit"`

		DeviceCgroupRules []string `json:"DeviceCgroupRules"`

		NetworkMode   string `json:"NetworkMode"`
		RestartPolicy struct {
			Name string `json:"Name"`
		} `json:"RestartPolicy"`
		PortBindings map[string][]struct {
			HostIP   string `json:"HostIp"`
			HostPort string `json:"HostPort"`
		} `json:"PortBindings"`
	} `json:"HostConfig"`
	NetworkSettings struct {
		Networks map[string]struct {
			IPAddress string `json:"IPAddress"`
		} `json:"Networks"`
	} `json:"NetworkSettings"`
}

type volumeInfo struct {
	Name   string            `json:"Name"`
	Labels map[string]string `json:"Labels"`
}
