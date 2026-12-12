package skills

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"

	"github.com/popcan-app/popcan/internal/agenttools"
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

func assetsModule(svc *assets.Service, sh *sharpen.Service, owner string, tr *trail) scripthost.Module {
	return scripthost.Module{
		"save": {Need: "widgets", Call: func(ctx context.Context, a []any) (any, error) {
			raw, err := imageBytes(a, 0)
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
			tr.sharpen(ctx, sh, owner, b64Arg(a, 0), saved)
			return saved.Ref, nil
		}},
	}
}

func testAssetsModule() scripthost.Module {
	return scripthost.Module{
		"save": {Call: func(_ context.Context, a []any) (any, error) {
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
