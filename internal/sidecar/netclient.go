package sidecar

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"slices"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/traffic"
)

var _ netplan.Client = (*Client)(nil)

func (c *Client) PutNet(ctx context.Context, s netplan.Sidecar) (netplan.Applied, error) {
	b, err := netplan.Encode(s)
	if err != nil {
		return netplan.Applied{}, err
	}
	var out netplan.Applied
	err = c.do(ctx, http.MethodPut, "/v1/net", nil, bytes.NewReader(b), int64(len(b)), &out)
	return out, err
}

func (c *Client) PutBlocklist(ctx context.Context, ref netplan.BlocklistRef, body io.Reader) error {
	if !slices.Contains(netplan.Blocklists, ref.ID) {
		return deviceapi.ErrInvalid
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.url("/v1/net/blocklists/"+ref.ID, nil), io.LimitReader(body, netplan.MaxBlocklist+1))
	if err != nil {
		return ErrBadEndpoint
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set(HeaderSHA256, ref.SHA256)
	return c.send(ctx, req)
}

func (c *Client) send(ctx context.Context, req *http.Request) error {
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
	return nil
}

func (c *Client) NetState(ctx context.Context) (netplan.State, error) {
	var s netplan.State
	err := c.do(ctx, http.MethodGet, "/v1/net/state", nil, nil, 0, &s)
	return s, err
}

func (c *Client) NetEvents(ctx context.Context, fn func(traffic.Event)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url("/v1/net/events", nil), nil)
	if err != nil {
		return ErrBadEndpoint
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return statusErr(res.StatusCode, data)
	}
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 64<<10), traffic.MaxEventLine)
	for sc.Scan() {
		if e, err := traffic.DecodeEvent(sc.Bytes()); err == nil {
			fn(e)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return ErrUnavailable
}
