package portal

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/sign"
)

var (
	ErrOrigin   = errors.New("portal: invalid origin")
	ErrStatus   = errors.New("portal: unexpected status")
	ErrTooLarge = errors.New("portal: response too large")
	ErrFetch    = errors.New("portal: request failed")
)

type Client struct {
	HTTP *http.Client
	Now  func() time.Time
}

func New(now func() time.Time) *Client {
	return &Client{HTTP: &http.Client{Timeout: 30 * time.Second}, Now: now}
}

func origin(portal string) (string, error) {
	u, err := url.Parse(portal)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", ErrOrigin
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !loopback(u.Hostname())) {
		return "", ErrOrigin
	}
	return u.Scheme + "://" + u.Host, nil
}

func loopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1" || strings.HasSuffix(host, ".test")
}

func (c *Client) get(ctx context.Context, portal, path string, signer sign.Signer) ([]byte, error) {
	o, err := origin(portal)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o+path, nil)
	if err != nil {
		return nil, ErrOrigin
	}
	req.Header.Set("Accept", "application/json")
	if signer != nil {
		sign.SignRequest(req, signer, nil, c.Now())
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, ErrFetch
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound && signer != nil {
		return nil, nil
	}
	if res.StatusCode != http.StatusOK {
		return nil, ErrStatus
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, bundle.MaxEnvelope+1))
	if err != nil {
		return nil, ErrFetch
	}
	if len(raw) > bundle.MaxEnvelope {
		return nil, ErrTooLarge
	}
	return raw, nil
}

func (c *Client) Bundle(ctx context.Context, portal string) ([]byte, error) {
	return c.get(ctx, portal, bundle.PathBundle, nil)
}

func (c *Client) State(ctx context.Context, portal string, signer sign.Signer) ([]byte, error) {
	if signer == nil {
		return nil, ErrFetch
	}
	return c.get(ctx, portal, bundle.PathState(signer.ID()), signer)
}
