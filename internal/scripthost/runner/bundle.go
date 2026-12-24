package runner

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/popcan-app/popcan/internal/scripthost"
)

const (
	// MaxBundle is how long one bundle session may take.
	MaxBundle = 2 * time.Minute
	// MaxBundleCode is the largest bundle a supervisor may answer.
	MaxBundleCode = 4 << 20

	bundleVersion = 1
	maxBundleText = 500
)

// ErrBundle is a bundle the supervisor refused; its text says why.
var ErrBundle = errors.New("runner: the packages cannot be bundled")

// BundleStarter opens sessions of the supervisor's bundler.
type BundleStarter interface {
	StartBundle(ctx context.Context) (Conn, error)
}

type bundleRequest struct {
	Version int               `json:"version"`
	Op      string            `json:"op"`
	Imports []string          `json:"imports"`
	Files   map[string]string `json:"files"`
}

type bundleAnswer struct {
	Kind  string `json:"kind"`
	Value *struct {
		Code string `json:"code"`
		Page
	} `json:"value"`
	Err *wireError `json:"err"`
}

// Bundle has the supervisor bundle the files of npm packages (node_modules/<name>/…) into one ES module
// whose default export maps each import to its namespace. Nothing of a package runs there.
func (h *Host) Bundle(ctx context.Context, imports []string, files map[string][]byte) (string, error) {
	ans, err := h.bundleSession(ctx, bundleRequest{Version: bundleVersion, Op: "bundle", Imports: append([]string{}, imports...), Files: encoded(files)})
	if err != nil {
		return "", err
	}
	return bundleCode(ans)
}

func encoded(files map[string][]byte) map[string]string {
	out := make(map[string]string, len(files))
	for p, b := range files {
		out[p] = base64.StdEncoding.EncodeToString(b)
	}
	return out
}

func (h *Host) bundleSession(ctx context.Context, req any) (bundleAnswer, error) {
	var ans bundleAnswer
	bs, ok := h.starter.(BundleStarter)
	if !ok {
		return ans, fmt.Errorf("%w: this engine cannot bundle packages", scripthost.ErrUnavailable)
	}
	ctx, cancel := context.WithTimeout(ctx, MaxBundle)
	defer cancel()
	c, err := bs.StartBundle(ctx)
	switch {
	case err == nil:
	case ctx.Err() != nil:
		return ans, scripthost.ErrTimeout
	case errors.Is(err, scripthost.ErrUnavailable):
		return ans, err
	default:
		return ans, scripthost.ErrUnavailable
	}
	defer func() { _ = c.Close() }()
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	if err := writeFrame(c, req); err != nil {
		if errors.Is(err, scripthost.ErrTooLarge) {
			return ans, fmt.Errorf("%w: the packages are too large to send", scripthost.ErrTooLarge)
		}
		return ans, bundleLost(ctx, err)
	}
	if err := readFrame(bufio.NewReader(c), &ans, MaxFrame); err != nil {
		return ans, bundleLost(ctx, err)
	}
	return ans, nil
}

func bundleLost(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return scripthost.ErrTimeout
	}
	if e, ok := errors.AsType[*exitError](err); ok && e.reason == "memory" {
		return fmt.Errorf("%w: memory while bundling", scripthost.ErrTooLarge)
	}
	if errors.Is(err, errFrame) || errors.Is(err, errItems) || errors.Is(err, errSize) {
		return scripthost.ErrPanic
	}
	return fmt.Errorf("%w: the bundle session ended early", scripthost.ErrUnavailable)
}

// refusedBundle is the error a bundle session answered. Its text names packages, their files and code of the
// page, so it is cut and cleaned before anyone sees it.
func refusedBundle(e *wireError, refused error) error {
	text := strings.TrimPrefix(strings.TrimPrefix(e.Text, "bundle: "), "page: ")
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || !unicode.IsPrint(r) && r != ' ' {
			return ' '
		}
		return r
	}, clip(text, maxBundleText))
	if len(e.Kinds) == 1 && e.Kinds[0] == "invalid" {
		return fmt.Errorf("%w: %s", refused, text)
	}
	return fmt.Errorf("%w: the bundler failed: %s", scripthost.ErrUnavailable, text)
}

func bundleCode(ans bundleAnswer) (string, error) {
	switch {
	case ans.Kind != kindDone:
		return "", scripthost.ErrPanic
	case ans.Err != nil:
		return "", refusedBundle(ans.Err, ErrBundle)
	case ans.Value == nil || ans.Value.Code == "":
		return "", scripthost.ErrPanic
	case len(ans.Value.Code) > MaxBundleCode:
		return "", fmt.Errorf("%w: the bundle is larger than 4 MiB", scripthost.ErrTooLarge)
	}
	return ans.Value.Code, nil
}
