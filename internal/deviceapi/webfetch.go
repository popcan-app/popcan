package deviceapi

import (
	"context"
	"encoding/json"
	"time"
	"unicode/utf8"
)

const (
	// FeatureWebFetch says that the phone's browser sends requests for the server (web.fetch).
	FeatureWebFetch = "webFetch"

	MaxWebFetchBody   = 512 << 10
	MaxWebFetchAnswer = 1 << 20
	maxWebHeaders     = 64
	maxWebHosts       = 256
	maxWebHeaderName  = 128
	webFetchGrace     = 10 * time.Second
)

// WebFetchRequest is sent with the cookies of Session, one that exists, or of the shared one when it is empty.
type WebFetchRequest struct {
	URL        string            `json:"url"`
	Method     string            `json:"method,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
	Body       []byte            `json:"body,omitempty"`
	Session    string            `json:"session,omitempty"`
	AllowHosts []string          `json:"allowHosts"`
	DenyHosts  []string          `json:"denyHosts,omitempty"`
	MaxBytes   int               `json:"maxBytes,omitempty"`
	TimeoutMs  int               `json:"timeoutMs,omitempty"`
}

type WebFetched struct {
	Status    int               `json:"status"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers"`
	Body      []byte            `json:"body"`
	Truncated bool              `json:"truncated"`
}

func (c *Client) WebFetch(ctx context.Context, req WebFetchRequest) (WebFetched, error) {
	if req.URL == "" || len(req.URL) > maxNavigateURL || !utf8.ValidString(req.URL) || hasControl(req.URL) || req.Session != "" && !ValidBrowserSession(req.Session) ||
		len(req.AllowHosts) == 0 || len(req.AllowHosts) > maxWebHosts || len(req.DenyHosts) > maxWebHosts || len(req.Headers) > maxWebHeaders || len(req.Body) > MaxWebFetchBody {
		return WebFetched{}, ErrInvalid
	}
	if req.MaxBytes <= 0 || req.MaxBytes > MaxWebFetchAnswer {
		req.MaxBytes = MaxWebFetchAnswer
	}
	if req.TimeoutMs > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(req.TimeoutMs)*time.Millisecond+webFetchGrace)
		defer cancel()
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "web.fetch", req, &raw); err != nil {
		return WebFetched{}, err
	}
	return DecodeWebFetch(raw, req.MaxBytes)
}

func DecodeWebFetch(raw []byte, limit int) (WebFetched, error) {
	var out WebFetched
	if len(raw) > DefaultMaxLine || json.Unmarshal(raw, &out) != nil || out.Status < 100 || out.Status > 599 || out.URL == "" || len(out.URL) > maxWebURL {
		return WebFetched{}, ErrProtocol
	}
	if len(out.Body) > limit {
		out.Body, out.Truncated = out.Body[:limit], true
	}
	for k, v := range out.Headers {
		if k == "" || len(k) > maxWebHeaderName || len(out.Headers) > maxWebHeaders {
			delete(out.Headers, k)
			continue
		}
		out.Headers[k] = truncate(v, maxWebText)
	}
	return out, nil
}
