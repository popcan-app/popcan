package webcontent

import (
	"context"
	"errors"
	"fmt"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

var fetchCodes = map[string]error{
	"bad_request":  fmt.Errorf("%w: the phone's browser does not take this request", agenttools.ErrInvalid),
	"no_slot":      fmt.Errorf("%w: the phone's browser was never opened on this display, so it has no profile to ask with; open the site there once with web_navigate", agenttools.ErrNotFound),
	"host_refused": fmt.Errorf("%w: the site, or an address it redirects to, is not in the allowed hosts or leads into a private network", agenttools.ErrDenied),
	"timeout":      fmt.Errorf("%w: the site did not answer the phone's browser in time", agenttools.ErrUnavailable),
	"too_large":    fmt.Errorf("%w: the phone's browser takes no request or answer of this size", agenttools.ErrTooLarge),
	"network":      fmt.Errorf("%w: the phone's browser got no complete answer from the site", agenttools.ErrUnavailable),
}

// Fetch has the browser send req with the cookies of slot, one of its profiles.
func (s *Service) Fetch(ctx context.Context, slot string, req fetch.BrowserRequest) (fetch.Response, error) {
	var out fetch.Response
	err := s.do(ctx, func(c *deviceapi.Client) error {
		if !c.Hello().Has(deviceapi.FeatureWebFetch) {
			return fmt.Errorf("%w: requests through the browser are not supported by this phone yet", agenttools.ErrUnsupported)
		}
		got, err := c.WebFetch(ctx, deviceapi.WebFetchRequest{
			URL: req.URL, Method: req.Method, Headers: req.Headers, Body: req.Body, Slot: slot, AllowHosts: req.AllowHosts, DenyHosts: req.DenyHosts,
			MaxBytes: req.MaxBytes, TimeoutMs: int(req.Timeout.Milliseconds()),
		})
		if known, ok := fetchCodes[deviceapi.Code(err)]; ok {
			return known
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			// The phone answers in order and ends the request when its caller leaves, so this connection serves nobody else.
			_ = c.Close()
			if ctx.Err() == nil {
				return fetchCodes["timeout"]
			}
		}
		if err != nil {
			return err
		}
		out = fetch.Answer(got.Status, got.URL, got.Headers, got.Body, req.MaxBytes)
		out.Truncated = out.Truncated || got.Truncated
		return nil
	})
	return out, err
}
