package decode

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

const (
	MaxOut    = 4 << 20
	maxLayers = 2
)

var ErrUnsupported = errors.New("decode: unsupported content encoding")

type Result struct {
	Body      []byte
	Encoding  string
	Truncated bool
}

// Body undoes the Content-Encoding of a captured body. A body cut short by the capture
// cap decodes as far as it goes; the output stops at MaxOut. Both mark Truncated.
func Body(b []byte, contentEncoding string, truncated bool) (Result, error) {
	layers := encodings(contentEncoding)
	res := Result{Body: b, Encoding: strings.Join(layers, ", "), Truncated: truncated}
	if len(layers) == 0 {
		if len(b) > MaxOut {
			res.Body, res.Truncated = b[:MaxOut], true
		}
		return res, nil
	}
	if len(layers) > maxLayers {
		return res, ErrUnsupported
	}
	for _, layer := range slices.Backward(layers) {
		out, cut, err := one(res.Body, layer)
		if err != nil {
			return Result{Encoding: res.Encoding, Truncated: true}, err
		}
		res.Body, res.Truncated = out, res.Truncated || cut
	}
	return res, nil
}

func encodings(h string) []string {
	var out []string
	for p := range strings.SplitSeq(strings.ToLower(h), ",") {
		p = strings.TrimSpace(p)
		if p != "" && p != "identity" {
			out = append(out, p)
		}
	}
	return out
}

func one(b []byte, enc string) ([]byte, bool, error) {
	var r io.Reader
	switch enc {
	case "gzip", "x-gzip":
		zr, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, false, err
		}
		zr.Multistream(true)
		r = zr
	case "deflate":
		if zr, err := zlib.NewReader(bytes.NewReader(b)); err == nil {
			r = zr
		} else {
			r = flate.NewReader(bytes.NewReader(b))
		}
	case "br":
		r = brotli.NewReader(bytes.NewReader(b))
	case "zstd":
		zr, err := zstd.NewReader(bytes.NewReader(b), zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true), zstd.WithDecoderMaxMemory(8<<20), zstd.WithDecoderMaxWindow(8<<20))
		if err != nil {
			return nil, false, err
		}
		defer zr.Close()
		r = zr
	default:
		return nil, false, ErrUnsupported
	}
	out, err := io.ReadAll(io.LimitReader(r, MaxOut+1))
	if len(out) > MaxOut {
		return out[:MaxOut], true, nil
	}
	if err != nil {
		if len(out) == 0 {
			return nil, false, err
		}
		return out, true, nil
	}
	return out, false, nil
}
