package runner_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
)

var tinyReact = map[string][]byte{
	"node_modules/react/package.json": []byte(`{"name":"react","version":"1.0.0","main":"index.js"}`),
	"node_modules/react/index.js": []byte(`export const useState = (v) => [v, () => {}]
export const useEffect = (f) => { f() }
export const createElement = (type, props) => ({ type, props })
`),
	"node_modules/react/jsx-runtime.js": []byte(`import { createElement } from "./index.js"
export const jsx = createElement
export const jsxs = createElement
`),
	"node_modules/react-dom/package.json": []byte(`{"name":"react-dom","version":"1.0.0"}`),
	"node_modules/react-dom/client.js":    []byte("export const createRoot = () => ({ render: () => {} })\n"),
}

func TestABookingPageIsBuiltAndItsServerHalfRuns(t *testing.T) {
	t.Parallel()
	h := bundler(t)
	page, err := h.BuildPage(t.Context(), publicpage.Booking, nil, tinyReact)
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"Europe/Berlin", "calendar", "requested", "popcan/public"} {
		if strings.Contains(page.Browser, gone) {
			t.Errorf("the page of a visitor holds %q", gone)
		}
	}
	if !strings.Contains(page.Browser, "Book 30 minutes") || strings.Join(page.Functions, ",") != "freeTimes,book" || len(page.Shared) != 0 {
		t.Fatalf("functions %v, shared %v", page.Functions, page.Shared)
	}
	if _, ok := page.Bookings["calls"]; !ok || !strings.Contains(string(page.Meta), "Book a call") {
		t.Fatalf("meta %s, bookings %v", page.Meta, page.Bookings)
	}
	files := scripthost.Files{"index.ts": page.Server}
	env := scripthost.Env{Limits: scripthost.Limits{Timeout: 10 * time.Second}}
	d, err := h.Describe(t.Context(), files, "index.ts", env)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Functions) != 2 || d.Functions[0].Name != "book" || !d.Functions[0].Mutates || strings.Join(d.Functions[0].Needs, ",") != "calendar.book" {
		t.Fatalf("described %+v", d.Functions)
	}
	if _, err := h.Call(t.Context(), files, "index.ts", "freeTimes", nil, false, env); !errors.Is(err, scripthost.ErrCapability) {
		t.Fatalf("without a calendar of the host: %v", err)
	}
}

func TestAPageThatReachesForTheServerIsRefusedWithItsLine(t *testing.T) {
	t.Parallel()
	h := bundler(t)
	src := strings.Replace(publicpage.Booking, "{status}</p>", "{status}{calls.free()}</p>", 1)
	before, _, _ := strings.Cut(src, "{calls.free()}")
	line := strings.Count(before, "\n") + 1
	_, err := h.BuildPage(t.Context(), src, nil, tinyReact)
	if !errors.Is(err, runner.ErrPage) || !strings.Contains(err.Error(), "calls stays on the server") || !strings.Contains(err.Error(), ": "+strconv.Itoa(line)+":") {
		t.Fatalf("line %d: %v", line, err)
	}
	_, err = h.BuildPage(t.Context(), strings.Repeat(" ", runner.MaxPageSource+1), nil, tinyReact)
	if !errors.Is(err, scripthost.ErrTooLarge) {
		t.Fatalf("got %v", err)
	}
	_, err = h.BuildPage(t.Context(), "const \x07 = `\n", nil, tinyReact)
	if !errors.Is(err, runner.ErrPage) || strings.ContainsAny(err.Error(), "\x07\n") {
		t.Fatalf("got %q", err)
	}
}

func TestAnEngineWithoutABundlerBuildsNoPage(t *testing.T) {
	t.Parallel()
	pool := runner.NewPool(runner.Local{Command: runnertest.Command(t)}, runner.Options{})
	t.Cleanup(func() { _ = pool.Close() })
	h := runner.New(&countingStarter{Starter: pool})
	if _, err := h.BuildPage(t.Context(), publicpage.Booking, nil, tinyReact); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}
