package portal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/export"
	"github.com/popcan-app/contracts/ingest"
	"github.com/popcan-app/contracts/sign"
	"github.com/popcan-app/contracts/tickets"

	"github.com/popcan-app/popcan/internal/link"
)

var (
	ErrOrigin   = link.ErrOrigin
	ErrStatus   = errors.New("portal: unexpected status")
	ErrTooLarge = errors.New("portal: response too large")
	ErrFetch    = errors.New("portal: request failed")
	ErrAsset    = fmt.Errorf("portal: asset does not match its reference: %w", link.ErrDocument)
)

// userAgent names the product alone. The version and what else popcan.app may know of this server is in a batch of statistics, and nowhere else.
const userAgent = "Popcan"

type Client struct {
	HTTP *http.Client
	Now  func() time.Time
}

func New(now func() time.Time) *Client {
	return &Client{HTTP: &http.Client{Timeout: 30 * time.Second, CheckRedirect: noRedirect}, Now: now}
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func origin(portal string) (string, error) { return link.Origin(portal) }

func (c *Client) do(req *http.Request) (*http.Response, error) {
	req.Header.Set("User-Agent", userAgent)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, ErrFetch
	}
	return res, nil
}

func readCapped(r io.Reader, limit int64) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, ErrFetch
	}
	if int64(len(raw)) > limit {
		return nil, ErrTooLarge
	}
	return raw, nil
}

func refusal(res *http.Response) error {
	body, _ := readCapped(res.Body, ingest.MaxAnswer)
	ans, err := ingest.DecodeAnswer(res.StatusCode, body)
	if err == nil {
		switch ans.Error {
		case ingest.KindMerged:
			return link.ErrMerged
		case ingest.KindDeleted:
			return link.ErrDeleted
		case ingest.KindRateLimited, ingest.KindUnavailable:
			return &link.Busy{After: max(ans.RetryAfter, retryHeader(res.Header))}
		}
		return ErrStatus
	}
	switch res.StatusCode {
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return &link.Busy{After: retryHeader(res.Header)}
	case http.StatusConflict:
		return link.ErrMerged
	case http.StatusGone:
		return link.ErrDeleted
	}
	return ErrStatus
}

func retryHeader(h http.Header) time.Duration {
	v := h.Get("Retry-After")
	if v == "" || len(v) > 7 {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0
	}
	return time.Duration(min(n, ingest.MaxRetryAfter)) * time.Second
}

func (c *Client) get(ctx context.Context, portal, target string, signer sign.Signer, readCtx bool) ([]byte, int, error) {
	o, err := origin(portal)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o+target, nil)
	if err != nil {
		return nil, 0, ErrOrigin
	}
	req.Header.Set("Accept", "application/json")
	if signer != nil {
		if readCtx {
			if err := export.SignRead(req, signer, c.Now()); err != nil {
				return nil, 0, ErrFetch
			}
		} else {
			sign.SignRequest(req, signer, nil, c.Now())
		}
	}
	res, err := c.do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotModified, http.StatusNotFound:
		return nil, res.StatusCode, nil
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return nil, res.StatusCode, link.ErrNoService
	default:
		return nil, res.StatusCode, refusal(res)
	}
	if t, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type")); t == "text/html" {
		return nil, res.StatusCode, link.ErrNoService
	}
	raw, err := readCapped(res.Body, bundle.MaxEnvelope)
	return raw, res.StatusCode, err
}

func (c *Client) Bundle(ctx context.Context, portal string) ([]byte, error) {
	raw, status, err := c.get(ctx, portal, bundle.PathBundle, nil, false)
	switch {
	case err != nil:
		return nil, err
	case status == http.StatusNotFound:
		return nil, link.ErrNoService
	case status != http.StatusOK:
		return nil, ErrStatus
	}
	return raw, nil
}

func (c *Client) State(ctx context.Context, portal string, signer sign.Signer) ([]byte, error) {
	if signer == nil {
		return nil, ErrFetch
	}
	raw, status, err := c.get(ctx, portal, bundle.PathState(signer.ID()), signer, false)
	if err != nil || status != http.StatusOK {
		return nil, err
	}
	return raw, nil
}

func (c *Client) ExportRead(ctx context.Context, portal string, signer sign.Signer) ([]byte, error) {
	if signer == nil {
		return nil, ErrFetch
	}
	raw, status, err := c.get(ctx, portal, export.Path(signer.ID()), signer, true)
	if err != nil || status != http.StatusOK {
		return nil, err
	}
	if len(raw) > export.MaxDocument {
		return nil, ErrTooLarge
	}
	return raw, nil
}

func (c *Client) post(ctx context.Context, portal, target string, body []byte, signReq func(*http.Request)) error {
	res, err := c.write(ctx, portal, target, body, func(r *http.Request) error { signReq(r); return nil })
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusAccepted {
		return refusal(res)
	}
	raw, err := readCapped(res.Body, ingest.MaxAnswer)
	if err != nil {
		return err
	}
	if _, err := ingest.DecodeAnswer(res.StatusCode, raw); err != nil {
		return ErrStatus
	}
	return nil
}

func (c *Client) write(ctx context.Context, portal, target string, body []byte, signReq func(*http.Request) error) (*http.Response, error) {
	o, err := origin(portal)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o+target, bytes.NewReader(body))
	if err != nil {
		return nil, ErrOrigin
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if err := signReq(req); err != nil {
		return nil, ErrFetch
	}
	return c.do(req)
}

// ask is write for whoever wants the answer itself. Something in between may answer without the words of the contract;
// only its wish to wait is heard then.
func (c *Client) ask(ctx context.Context, portal, target string, body []byte, signReq func(*http.Request) error) (ingest.Answer, error) {
	res, err := c.write(ctx, portal, target, body, signReq)
	if err != nil {
		return ingest.Answer{}, err
	}
	defer res.Body.Close()
	return answer(res)
}

func answer(res *http.Response) (ingest.Answer, error) {
	raw, err := readCapped(res.Body, ingest.MaxAnswer)
	if err != nil {
		return ingest.Answer{}, err
	}
	ans, err := ingest.DecodeAnswer(res.StatusCode, raw)
	if err == nil {
		ans.RetryAfter = max(ans.RetryAfter, retryHeader(res.Header))
		return ans, nil
	}
	switch res.StatusCode {
	case http.StatusTooManyRequests:
		return ingest.Answer{Status: res.StatusCode, Error: ingest.KindRateLimited, RetryAfter: retryHeader(res.Header)}, nil
	case http.StatusServiceUnavailable:
		return ingest.Answer{Status: res.StatusCode, Error: ingest.KindUnavailable, RetryAfter: retryHeader(res.Header)}, nil
	}
	return ingest.Answer{}, ErrStatus
}

// Batch sends statistics, signed at a time the caller chose.
func (c *Client) Batch(ctx context.Context, portal string, signer sign.Signer, body []byte, at time.Time) (ingest.Answer, error) {
	if signer == nil {
		return ingest.Answer{}, ErrFetch
	}
	return c.ask(ctx, portal, ingest.PathBatches, body, func(r *http.Request) error {
		sign.SignRequest(r, signer, body, at)
		return nil
	})
}

func (c *Client) EraseStatistics(ctx context.Context, portal string, signer sign.Signer, at time.Time) (ingest.Answer, error) {
	if signer == nil {
		return ingest.Answer{}, ErrFetch
	}
	return c.ask(ctx, portal, ingest.PathStatisticsDelete(signer.ID()), nil, func(r *http.Request) error {
		return ingest.SignErasure(r, signer, at)
	})
}

// Letter sends a sealed letter to support.
func (c *Client) Letter(ctx context.Context, portal string, signer sign.Signer, body []byte) (ingest.Answer, error) {
	if signer == nil {
		return ingest.Answer{}, ErrFetch
	}
	return c.ask(ctx, portal, tickets.Path(signer.ID()), body, func(r *http.Request) error {
		return tickets.SignLetter(r, signer, body, c.Now())
	})
}

// Box asks for the answers of support. Without an error and without bytes there are none.
func (c *Client) Box(ctx context.Context, portal string, signer sign.Signer) ([]byte, ingest.Answer, error) {
	if signer == nil {
		return nil, ingest.Answer{}, ErrFetch
	}
	o, err := origin(portal)
	if err != nil {
		return nil, ingest.Answer{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o+tickets.Path(signer.ID()), nil)
	if err != nil {
		return nil, ingest.Answer{}, ErrOrigin
	}
	req.Header.Set("Accept", "application/json")
	if err := tickets.SignRead(req, signer, c.Now()); err != nil {
		return nil, ingest.Answer{}, ErrFetch
	}
	res, err := c.do(req)
	if err != nil {
		return nil, ingest.Answer{}, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
		raw, err := readCapped(res.Body, tickets.MaxBox)
		return raw, ingest.Answer{Status: res.StatusCode}, err
	case http.StatusNotFound:
		return nil, ingest.Answer{Status: res.StatusCode}, nil
	}
	ans, err := answer(res)
	return nil, ans, err
}

func (c *Client) Delete(ctx context.Context, portal string, signer sign.Signer) error {
	if signer == nil {
		return ErrFetch
	}
	return c.post(ctx, portal, ingest.PathDelete(signer.ID()), nil, func(r *http.Request) {
		sign.SignRequest(r, signer, nil, c.Now())
	})
}

func (c *Client) Export(ctx context.Context, portal string, signer sign.Signer, body []byte) error {
	if signer == nil {
		return ErrFetch
	}
	return c.post(ctx, portal, export.Path(signer.ID()), body, func(r *http.Request) {
		sign.SignRequest(r, signer, body, c.Now())
	})
}

func (c *Client) Merge(ctx context.Context, portal string, from, into sign.Signer, body []byte) error {
	if from == nil || into == nil {
		return ErrFetch
	}
	return c.post(ctx, portal, ingest.PathMerges, body, func(r *http.Request) {
		sign.SignMerge(r, from, into, body, c.Now())
	})
}

func (c *Client) Asset(ctx context.Context, a bundle.Asset, limit int64) ([]byte, error) {
	if a.Size < 1 || a.Size > limit || len(a.SHA256) != sha256.Size*2 {
		return nil, ErrTooLarge
	}
	u, err := url.Parse(a.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, ErrOrigin
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, ErrOrigin
	}
	res, err := c.do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, refusal(res)
	}
	if res.ContentLength > a.Size {
		return nil, ErrAsset
	}
	raw, err := readCapped(res.Body, a.Size)
	if err != nil {
		if errors.Is(err, ErrTooLarge) {
			return nil, ErrAsset
		}
		return nil, err
	}
	sum := sha256.Sum256(raw)
	if int64(len(raw)) != a.Size || hex.EncodeToString(sum[:]) != a.SHA256 {
		return nil, ErrAsset
	}
	return raw, nil
}
