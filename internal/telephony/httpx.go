package telephony

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
)

const MaxResponse = 2 << 20

func Do(ctx context.Context, c *http.Client, req *http.Request) (int, []byte, error) {
	req = req.WithContext(ctx)
	res, err := c.Do(req)
	if err != nil {
		if op, ok := errors.AsType[*net.OpError](err); ok && op.Op == "dial" {
			return 0, nil, ErrConnect
		}
		return 0, nil, ErrUnsure
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(res.Body, MaxResponse+1))
	if err != nil {
		return res.StatusCode, nil, ErrUnsure
	}
	if len(b) > MaxResponse {
		return res.StatusCode, nil, ErrProvider
	}
	return res.StatusCode, b, nil
}

func StatusErr(code int) error {
	switch {
	case code >= 200 && code < 300:
		return nil
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return ErrAuth
	case code >= 400 && code < 500:
		return ErrRejected
	}
	return ErrProvider
}
