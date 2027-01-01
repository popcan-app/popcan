package skills

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skillfiles"
)

func everyModule(t *testing.T) map[string]map[string]scripthost.Module {
	t.Helper()
	files := scripthost.Files{}
	test := testModules(files)
	maps.Copy(test, testCommModules(files))
	maps.Copy(test, declareModules())
	test["hooks"], test["task"], test["artifacts"] = testHooksModule(files), testTaskModule(files), testArtifacts("x")
	data := agentdata.New(t.TempDir(), fixedTestClock)
	t.Cleanup(func() { _ = data.Close() })
	s := &Service{deps: Deps{Devices: fake.New(), WebContent: fake.WebContent{}, Data: data}, now: fixedTestClock}
	real := s.modules("x", []string{"*"}, []string{"*"}, 0)
	maps.Copy(real["devices"], switchModule(s.switcher(), appScope{any: true}))
	real["signin"] = signInModule(nil, SignInCaller{}, signInScope{}, 0)
	delete(real, "task")
	delete(real, "settings")
	return map[string]map[string]scripthost.Module{"test": test, "real": real}
}

func TestEveryErrorOfACallNamesIt(t *testing.T) {
	t.Parallel()
	bare := []string{
		"not found", "bad arguments", "invalid request", "invalid", "unavailable", "operation unsupported", "denied by policy", "limit exceeded", "script error",
		"message not found", "host call failed", "it failed without saying why",
	}
	for kind, mods := range everyModule(t) {
		asked := 0
		for module, m := range nameCalls(mods, kind == "test") {
			for name, f := range m {
				if f.Call == nil || module == "image" && name == "codes" {
					continue
				}
				for _, a := range [][]any{nil, {"nope"}, {"com.nobody.example"}, {float64(0), "com.nobody.example"}, {float64(77)}, {"nope", "nope", "nope"}, {map[string]any{}}, {float64(0), map[string]any{"text": "Nope"}, map[string]any{"kind": "click"}}} {
					_, err := f.Call(context.Background(), a)
					if err == nil || errors.Is(err, ErrWaiting) || errors.Is(err, ErrStopped) {
						continue
					}
					asked++
					said := errtext.Of(err)
					full := module + "." + name
					if outer, ok := innerCalls[full]; ok {
						full = outer
					}
					_, why, ok := strings.Cut(said, full)
					if _, after, cut := strings.Cut(why, ": "); cut && ok {
						why = after
					}
					if !ok || slices.Contains(bare, strings.TrimSpace(why)) {
						t.Errorf("%s %s%v: %q", kind, full, a, said)
					}
				}
			}
		}
		if asked < 50 {
			t.Errorf("%s: only %d calls failed", kind, asked)
		}
	}
}

func TestANamedErrorIsStillWhatItWas(t *testing.T) {
	t.Parallel()
	for _, err := range []error{
		toolErr(agenttools.ErrUnavailable), toolErr(agenttools.ErrNotFound), fmt.Errorf("%w: needs apps:x", scripthost.ErrCapability),
		storageErr(skillfiles.ErrNotFound), ErrRefused, fmt.Errorf("%w: requests per run", scripthost.ErrTooLarge),
	} {
		got := nameCall("devices", "launch", []any{float64(0), "com.shop.example"}, err, false)
		if !errors.Is(got, err) || ClassOf(causeOf(got)) != ClassOf(causeOf(err)) || !strings.Contains(got.Error(), `devices.launch "com.shop.example": `) {
			t.Errorf("%v became %v", err, got)
		}
	}
	for _, err := range []error{ErrWaiting, ErrStopped, ErrHandoff, context.Canceled} {
		if got := nameCall("ask", "payment", nil, err, false); got != err { //nolint:errorlint // the very same
			t.Errorf("%v became %v", err, got)
		}
	}
}

func TestANamedErrorKeepsSecrets(t *testing.T) {
	t.Parallel()
	const secret = "hunter2-s3cret"
	for full, a := range map[string][]any{
		"devices.text":  {float64(0), secret},
		"devices.paste": {float64(0), secret},
		"devices.act":   {float64(0), map[string]any{"text": "Password"}, map[string]any{"kind": "setText", "text": secret}},
		"http.fetch":    {"https://api.shop.example/v1?token=" + secret, map[string]any{"headers": map[string]any{"authorization": secret}}},
		"kv.set":        {"k", secret},
		"sms.send":      {"+37060000000", secret},
		"storage.write": {"a.txt", secret},
		"traffic.replay": {
			float64(1), map[string]any{"path": "/v1", "query": map[string]any{"token": secret}},
		},
	} {
		module, name, _ := strings.Cut(full, ".")
		if got := nameCall(module, name, a, toolErr(agenttools.ErrNotFound), true).Error(); strings.Contains(got, secret) || !strings.Contains(got, full) {
			t.Errorf("%s: %s", full, got)
		}
	}
}
