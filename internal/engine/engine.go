// Package engine speaks to a container engine: Podman over the API of Docker, and its own where it needs it.
package engine

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	Version      = "/v1.43"
	maxVersion   = 64
	maxJSON      = 4 << 20
	maxEventLine = 1 << 20
	oomWait      = 2 * time.Second
)

var (
	ErrUnavailable = errors.New("engine: not available")
	ErrInvalid     = errors.New("engine: not a request")
	ErrMissing     = errors.New("docker: no such object")
	ErrConflict    = errors.New("docker: conflict")
	ErrNotModified = errors.New("docker: not modified")
)

type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return "docker: engine error" }

const libpodVersion = "/v4.0.0"

var probeTimeout = 10 * time.Second

// DefaultSocket is where popcan-server mounts Podman's socket. It speaks Docker's API.
const DefaultSocket = "/run/podman/podman.sock"

type Engine struct {
	hc       *http.Client
	root     string
	mu       sync.Mutex
	version  string
	libpod   string
	memTotal int64
}

func New(socket string) *Engine {
	if strings.HasPrefix(socket, "http://") {
		return &Engine{hc: &http.Client{Transport: &http.Transport{MaxIdleConns: 8, IdleConnTimeout: 30 * time.Second}}, root: strings.TrimRight(socket, "/")}
	}
	path := strings.TrimPrefix(socket, "unix://")
	return Over(func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", path)
	})
}

// Over speaks to an engine whose socket the caller opens in a way of its own.
func Over(dial func(context.Context) (net.Conn, error)) *Engine {
	tr := &http.Transport{
		DialContext:     func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) },
		MaxIdleConns:    8,
		IdleConnTimeout: 30 * time.Second,
	}
	return &Engine{hc: &http.Client{Transport: tr}, root: "http://docker"}
}

func (e *Engine) base(ctx context.Context) (string, error) {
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
		return "", ErrInvalid
	}
	res, err := e.hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", ErrUnavailable
	}
	defer res.Body.Close()
	var v struct {
		MinAPIVersion string
		Components    []struct{ Name string }
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, maxJSON)).Decode(&v) != nil {
		return "", ErrUnavailable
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
		return Version
	}
	return "/v1." + strconv.Itoa(mi)
}

func (e *Engine) Request(ctx context.Context, method, path string, q url.Values, body io.Reader, contentType string) (*http.Response, error) {
	base, err := e.base(ctx)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(path, "/libpod/") {
		e.mu.Lock()
		prefix := e.libpod
		e.mu.Unlock()
		if prefix == "" {
			return nil, ErrMissing
		}
		base = e.root + prefix
	}
	u := base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, ErrInvalid
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return e.send(ctx, req)
}

// Duplex starts a stream both sides write to. Closing it is the only way to end it: ctx is not watched any more. in is nil or
// what the engine reads as JSON first.
func (e *Engine) Duplex(ctx context.Context, path string, q url.Values, in any) (io.ReadWriteCloser, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, ErrInvalid
		}
		body = bytes.NewReader(b)
	}
	base, err := e.base(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path+"?"+q.Encode(), body)
	if err != nil {
		return nil, ErrInvalid
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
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
		return nil, ErrUnavailable
	}
	return rw, nil
}

func (e *Engine) send(ctx context.Context, req *http.Request) (*http.Response, error) {
	res, err := e.hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrUnavailable
	}
	if res.StatusCode >= 300 {
		defer res.Body.Close()
		var m struct {
			Message string `json:"message"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&m)
		switch res.StatusCode {
		case http.StatusNotModified:
			return nil, ErrNotModified
		case http.StatusNotFound:
			return nil, ErrMissing
		case http.StatusConflict:
			return nil, ErrConflict
		}
		return nil, &Error{Status: res.StatusCode, Message: m.Message}
	}
	return res, nil
}

func (e *Engine) Do(ctx context.Context, method, path string, q url.Values, in, out any) error {
	var body io.Reader
	ct := ""
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return ErrInvalid
		}
		body, ct = bytes.NewReader(b), "application/json"
	}
	res, err := e.Request(ctx, method, path, q, body, ct)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, maxJSON))
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxJSON)).Decode(out); err != nil {
		return ErrUnavailable
	}
	return nil
}

// Raw sends a body that is not JSON.
func (e *Engine) Raw(ctx context.Context, method, path string, q url.Values, body []byte, contentType string) error {
	res, err := e.Request(ctx, method, path, q, bytes.NewReader(body), contentType)
	if err != nil {
		return err
	}
	return res.Body.Close()
}

// Podman says that the engine is one, as far as it answers.
func (e *Engine) Podman(ctx context.Context) bool {
	if _, err := e.base(ctx); err != nil {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.libpod != ""
}

// OutOfMemory says that the kernel killed a container that ended. The engine may learn that a moment after the end.
func (e *Engine) OutOfMemory(ctx context.Context, name string) bool {
	ctx, cancel := context.WithTimeout(ctx, oomWait)
	defer cancel()
	t := time.NewTicker(oomWait / 20)
	defer t.Stop()
	for {
		var c ContainerInfo
		if err := e.Do(ctx, http.MethodGet, "/containers/"+url.PathEscape(name)+"/json", nil, nil, &c); err != nil || c.State.OOMKilled {
			return err == nil
		}
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
		}
	}
}

// HostMemory is all memory of the host in bytes, 0 while the engine does not say.
func (e *Engine) HostMemory(ctx context.Context) int64 {
	e.mu.Lock()
	known := e.memTotal
	e.mu.Unlock()
	if known > 0 {
		return known
	}
	var info struct{ MemTotal int64 }
	if err := e.Do(ctx, http.MethodGet, "/info", nil, nil, &info); err != nil || info.MemTotal <= 0 {
		return 0
	}
	e.mu.Lock()
	e.memTotal = info.MemTotal
	e.mu.Unlock()
	return info.MemTotal
}

func (e *Engine) CreateInternal(ctx context.Context, name string, labels map[string]string) error {
	body := map[string]any{"name": name, "driver": "bridge", "internal": true, "dns_enabled": false, "labels": labels}
	err := e.Do(ctx, http.MethodPost, "/libpod/networks/create", nil, body, nil)
	if errors.Is(err, ErrConflict) {
		return nil
	}
	return err
}

func (e *Engine) Stream(ctx context.Context, method, path string, q url.Values, opened func(), each func(line []byte) error) error {
	res, err := e.Request(ctx, method, path, q, nil, "")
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
		return ErrUnavailable
	}
	return nil
}

func Filters(kv map[string][]string) url.Values {
	b, _ := json.Marshal(kv)
	return url.Values{"filters": {string(b)}}
}

type Mount struct {
	Type     string `json:"Type"`
	Source   string `json:"Source,omitempty"`
	Target   string `json:"Target"`
	ReadOnly bool   `json:"ReadOnly,omitempty"`
}

type DeviceMapping struct {
	PathOnHost        string `json:"PathOnHost"`
	PathInContainer   string `json:"PathInContainer"`
	CgroupPermissions string `json:"CgroupPermissions"`
}

type HostConfig struct {
	NetworkMode       string            `json:"NetworkMode,omitempty"`
	CapDrop           []string          `json:"CapDrop,omitempty"`
	CapAdd            []string          `json:"CapAdd,omitempty"`
	SecurityOpt       []string          `json:"SecurityOpt,omitempty"`
	Devices           []DeviceMapping   `json:"Devices,omitempty"`
	DeviceCgroupRules []string          `json:"DeviceCgroupRules,omitempty"`
	CgroupnsMode      string            `json:"CgroupnsMode,omitempty"`
	Mounts            []Mount           `json:"Mounts,omitempty"`
	NanoCpus          int64             `json:"NanoCpus,omitempty"`
	Memory            int64             `json:"Memory,omitempty"`
	OomScoreAdj       int               `json:"OomScoreAdj,omitempty"`
	MemorySwap        int64             `json:"MemorySwap,omitempty"`
	PidsLimit         int64             `json:"PidsLimit,omitempty"`
	ReadonlyRootfs    bool              `json:"ReadonlyRootfs,omitempty"`
	Tmpfs             map[string]string `json:"Tmpfs,omitempty"`
	Init              bool              `json:"Init,omitempty"`
	AutoRemove        bool              `json:"AutoRemove,omitempty"`
	LogConfig         *LogConfig        `json:"LogConfig,omitempty"`
	Ulimits           []Ulimit          `json:"Ulimits,omitempty"`
	RestartPolicy     struct {
		Name string `json:"Name"`
	} `json:"RestartPolicy"`
}

type Ulimit struct {
	Name string `json:"Name"`
	Soft int64  `json:"Soft"`
	Hard int64  `json:"Hard"`
}

type LogConfig struct {
	Type   string            `json:"Type"`
	Config map[string]string `json:"Config,omitempty"`
}

func CappedLog() *LogConfig {
	return &LogConfig{Type: "json-file", Config: map[string]string{"max-size": "512k", "max-file": "2"}}
}

type ContainerConfig struct {
	Image       string            `json:"Image"`
	WorkingDir  string            `json:"WorkingDir,omitempty"`
	Cmd         []string          `json:"Cmd,omitempty"`
	Env         []string          `json:"Env,omitempty"`
	User        string            `json:"User,omitempty"`
	Labels      map[string]string `json:"Labels"`
	OpenStdin   bool              `json:"OpenStdin,omitempty"`
	StdinOnce   bool              `json:"StdinOnce,omitempty"`
	StopTimeout int               `json:"StopTimeout,omitempty"`
	HostConfig  HostConfig        `json:"HostConfig"`
}

type ContainerInfo struct {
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

		MemorySwap int64 `json:"MemorySwap"`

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
	Mounts []struct {
		Source      string `json:"Source"`
		Destination string `json:"Destination"`
	} `json:"Mounts"`
	NetworkSettings struct {
		Networks map[string]struct {
			IPAddress string `json:"IPAddress"`
		} `json:"Networks"`
	} `json:"NetworkSettings"`
}

type VolumeInfo struct {
	Name   string            `json:"Name"`
	Labels map[string]string `json:"Labels"`
}

// Unframe joins both outputs of the engine's multiplexed stream; a container with a terminal has no frames.
func Unframe(b []byte) []byte {
	var out bytes.Buffer
	for rest := b; len(rest) > 0; {
		if len(rest) < 8 || rest[0] > 2 || rest[1]|rest[2]|rest[3] != 0 {
			if out.Len() == 0 {
				return b
			}
			break
		}
		n := min(uint64(binary.BigEndian.Uint32(rest[4:8])), uint64(len(rest)-8))
		out.Write(rest[8 : 8+n])
		rest = rest[8+n:]
	}
	return out.Bytes()
}

// Frames reads the multiplexed stream of a log line by line, up to most bytes. failed marks the second output.
func Frames(r io.Reader, plain bool, most int64, each func(failed bool, line string)) error {
	rest := map[bool][]byte{}
	take := func(failed bool, b []byte) {
		b = append(rest[failed], b...)
		for {
			i := bytes.IndexByte(b, '\n')
			if i < 0 {
				break
			}
			each(failed, strings.TrimSuffix(string(b[:i]), "\r"))
			b = b[i+1:]
		}
		rest[failed] = b
	}
	in := bufio.NewReader(io.LimitReader(r, most))
	head, buf := make([]byte, 8), make([]byte, 32<<10)
	for {
		failed, n := false, len(buf)
		if !plain {
			if _, err := io.ReadFull(in, head); err != nil {
				break
			}
			if head[0] > 2 || head[1]|head[2]|head[3] != 0 {
				return ErrUnavailable
			}
			failed, n = head[0] == 2, int(binary.BigEndian.Uint32(head[4:]))
		}
		for n > 0 {
			got, err := in.Read(buf[:min(n, len(buf))])
			take(failed, buf[:got])
			if err != nil {
				n = -1
				break
			}
			if !plain {
				n -= got
			}
		}
		if n < 0 {
			break
		}
	}
	for _, failed := range []bool{false, true} {
		if len(rest[failed]) > 0 {
			each(failed, string(rest[failed]))
		}
	}
	return nil
}
