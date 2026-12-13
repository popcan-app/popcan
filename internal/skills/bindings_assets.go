package skills

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/agenttools/images"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/barcode"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/sharpen"
)

func imageBytes(args []any, i int) ([]byte, error) {
	if i >= len(args) {
		return nil, errArgs
	}
	var s string
	switch v := args[i].(type) {
	case string:
		s = v
	case map[string]any:
		d, ok := v["data"].(string)
		if !ok {
			return nil, errArgs
		}
		s = d
	default:
		return nil, errArgs
	}
	if len(s) > assets.MaxBytes*4/3+4 {
		return nil, agenttools.ErrTooLarge
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, errArgs
	}
	return b, nil
}

func scanCodes(a []any) (any, error) {
	raw, err := imageBytes(a, 0)
	if err != nil {
		return nil, err
	}
	img, _, err := images.Decode(raw)
	if err != nil {
		return nil, err
	}
	found, err := barcode.Scan(img)
	if err != nil {
		return nil, agenttools.ErrTooLarge
	}
	return found, nil
}

const MaxImageURLsPerRun = 100

func imageURL(args []any, i int) (string, bool) {
	if i >= len(args) {
		return "", false
	}
	u, ok := args[i].(string)
	return u, ok && (strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://"))
}

func imageFetcher(granted []string, c httpDoer) func(ctx context.Context, url string) ([]byte, error) {
	var count atomic.Int32
	return func(ctx context.Context, url string) ([]byte, error) {
		if !scripthost.Granted(granted, "net") {
			return nil, fmt.Errorf("%w: assets.save from a URL needs net", scripthost.ErrCapability)
		}
		if count.Add(1) > MaxImageURLsPerRun {
			return nil, fmt.Errorf("%w: images fetched by URL per run (at most %d)", scripthost.ErrTooLarge, MaxImageURLsPerRun)
		}
		if c == nil {
			return nil, agenttools.ErrUnavailable
		}
		resp, err := c.Do(ctx, fetch.Request{URL: url, MaxBytes: assets.MaxBytes})
		if err != nil {
			return nil, err
		}
		if resp.Truncated {
			return nil, assets.ErrTooLarge
		}
		if resp.Status < 200 || resp.Status > 299 || resp.Encoding != "base64" {
			return nil, fmt.Errorf("%w: the URL answered %d, not an image", agenttools.ErrInvalid, resp.Status)
		}
		b, err := base64.StdEncoding.DecodeString(resp.Body)
		if err != nil {
			return nil, assets.ErrInvalid
		}
		return b, nil
	}
}

func assetsModule(svc *assets.Service, sh *sharpen.Service, owner string, tr *trail, fetchImage func(ctx context.Context, url string) ([]byte, error)) scripthost.Module {
	return scripthost.Module{
		"save": {Need: "widgets", Call: func(ctx context.Context, a []any) (any, error) {
			var (
				raw []byte
				err error
			)
			url, isURL := imageURL(a, 0)
			switch {
			case isURL && fetchImage == nil:
				err = agenttools.ErrUnavailable
			case isURL:
				raw, err = fetchImage(ctx, url)
			default:
				raw, err = imageBytes(a, 0)
			}
			if err != nil {
				return nil, toolErr(err)
			}
			if svc == nil {
				return nil, toolErr(agenttools.ErrUnavailable)
			}
			saved, err := svc.Save(ctx, owner, raw)
			if err != nil {
				return nil, toolErr(err)
			}
			if !isURL {
				tr.sharpen(ctx, sh, owner, b64Arg(a, 0), saved)
			}
			return saved.Ref, nil
		}},
	}
}

func testAssetsModule() scripthost.Module {
	return scripthost.Module{
		"save": {Call: func(_ context.Context, a []any) (any, error) {
			if url, ok := imageURL(a, 0); ok {
				sum := sha256.Sum256([]byte(url))
				return assets.Ref(hex.EncodeToString(sum[:])), nil
			}
			raw, err := imageBytes(a, 0)
			if err != nil {
				return nil, toolErr(err)
			}
			enc, _, _, err := assets.Normalize(raw)
			if err != nil {
				return nil, toolErr(err)
			}
			sum := sha256.Sum256(enc)
			return assets.Ref(hex.EncodeToString(sum[:])), nil
		}},
	}
}
