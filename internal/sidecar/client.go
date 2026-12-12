package sidecar

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/netplan"
)

const MinTokenLen = 32

var (
	ErrUnauthorized = errors.New("sidecar: unauthorized")
	ErrUnavailable  = errors.New("sidecar: unavailable")
	ErrBusy         = errors.New("sidecar: busy")
	ErrBadEndpoint  = errors.New("sidecar: bad endpoint")
)

type Client struct {
	base  *url.URL
	token string
	http  *http.Client
	peer  *uint32
}

func (c *Client) WithPeer(uid uint32) *Client {
	n := *c
	n.peer = &uid
	return &n
}

func (c *Client) Peer() (uint32, bool) {
	if c.peer == nil {
		return 0, false
	}
	return *c.peer, true
}

func NewClient(endpoint, token string, hc *http.Client) (*Client, error) {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(token) < MinTokenLen {
		return nil, ErrBadEndpoint
	}
	if hc == nil {
		hc = &http.Client{Timeout: 0}
	}
	return &Client{base: u, token: token, http: hc}, nil
}

func (c *Client) url(path string, q url.Values) string {
	u := *c.base
	u.Path = strings.TrimRight(u.Path, "/") + path
	if c.peer != nil {
		if q == nil {
			q = url.Values{}
		}
		q.Set("peer", strconv.FormatUint(uint64(*c.peer), 10))
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func (c *Client) do(ctx context.Context, method, path string, q url.Values, body io.Reader, size int64, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.url(path, q), body)
	if err != nil {
		return ErrBadEndpoint
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.ContentLength = size
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrUnavailable
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return ErrUnavailable
	}
	if res.StatusCode != http.StatusOK {
		return statusErr(res.StatusCode, data)
	}
	if out != nil && json.Unmarshal(data, out) != nil {
		return deviceapi.ErrProtocol
	}
	return nil
}

func statusErr(status int, data []byte) error {
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(data, &e)
	switch {
	case status == http.StatusUnauthorized:
		return ErrUnauthorized
	case status == http.StatusConflict && e.Error.Code == "stale":
		return netplan.ErrStale
	case e.Error.Code == "peer_mismatch" && status == http.StatusBadGateway:
		return ErrPeer
	case e.Error.Code == "busy" && status == http.StatusServiceUnavailable:
		return ErrBusy
	case status == http.StatusBadGateway && e.Error.Code != "" && len(e.Error.Code) <= 64:
		return &deviceapi.Error{Code: e.Error.Code}
	case status == http.StatusBadRequest || status == http.StatusRequestEntityTooLarge:
		return deviceapi.ErrInvalid
	}
	return ErrUnavailable
}

func (c *Client) Health(ctx context.Context) (Health, error) {
	var h Health
	err := c.do(ctx, http.MethodGet, "/v1/health", nil, nil, 0, &h)
	return h, err
}

func (c *Client) Hello(ctx context.Context) (deviceapi.Hello, error) {
	var h deviceapi.Hello
	err := c.do(ctx, http.MethodGet, "/v1/hello", nil, nil, 0, &h)
	return h, err
}

func (c *Client) Upload(ctx context.Context, h deviceapi.UploadHeader, body io.Reader) (deviceapi.UploadResult, error) {
	if err := h.Validate(); err != nil {
		return deviceapi.UploadResult{}, err
	}
	q := url.Values{"id": {h.ID}}
	if h.Name != "" {
		q.Set("name", h.Name)
	}
	var res deviceapi.UploadResult
	err := c.do(ctx, http.MethodPut, "/v1/packages/uploads", q, io.LimitReader(body, h.Size), h.Size, &res)
	return res, err
}

func (c *Client) Tunnel(ctx context.Context) (net.Conn, error) {
	return c.tunnel(ctx, "/v1/proto", deviceapi.DefaultMaxLine+1)
}

func (c *Client) Socket(ctx context.Context, name string) (net.Conn, error) {
	if _, ok := SideSocket(name); !ok {
		return nil, ErrUnsupported
	}
	return c.tunnel(ctx, "/v1/sockets/"+name, sideReadLimit)
}

const sideReadLimit = 4 << 20

func (c *Client) tunnel(ctx context.Context, path string, limit int64) (net.Conn, error) {
	u := c.url(path, nil)
	u = "ws" + strings.TrimPrefix(u, "http")
	ws, res, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPClient: c.http, HTTPHeader: http.Header{"Authorization": {"Bearer " + c.token}}})
	var body []byte
	if res != nil && res.Body != nil {
		body, _ = io.ReadAll(io.LimitReader(res.Body, 4096))
		_ = res.Body.Close()
	}
	if err != nil {
		if res != nil && res.StatusCode != http.StatusSwitchingProtocols {
			return nil, statusErr(res.StatusCode, body)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrUnavailable
	}
	ws.SetReadLimit(limit)
	lctx, cancel := context.WithCancel(context.Background())
	return &tunnel{Conn: websocket.NetConn(lctx, ws, websocket.MessageBinary), cancel: cancel}, nil
}

type tunnel struct {
	net.Conn
	cancel context.CancelFunc
}

func (t *tunnel) Close() error {
	err := t.Conn.Close()
	t.cancel()
	return err
}

func (c *Client) Dial(ctx context.Context) (*deviceapi.Client, error) {
	conn, err := c.Tunnel(ctx)
	if err != nil {
		return nil, err
	}
	dc, err := deviceapi.New(ctx, conn, deviceapi.Options{HelloTimeout: 15 * time.Second, MaxLine: deviceapi.FrameMaxLine})
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return dc, nil
}
