package skills

import (
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"maps"
	"math/rand/v2"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/takes"
)

// PlayTake runs a function of the files against a take. The database and the storage are real, empty and gone afterwards;
// everything else answers from the take, so nothing reaches a device, the network or a store.
func (s *Service) PlayTake(ctx context.Context, files scripthost.Files, t takes.Take, mode takes.Mode) (takes.Result, takes.Take) {
	slug, fn, err := ParseRef(t.Ref)
	if err != nil {
		return takes.Result{Error: "the take names no function"}, takes.Take{}
	}
	mods := s.modules(slug, nil, nil, 0)
	mods["signin"] = signInModule(nil, SignInCaller{}, signInScope{}, 0)
	mods["ask"] = testAskModule(nil)
	mods["artifacts"] = s.runArtifacts(slug, nil, Hooks{}, &life{ended: true})
	maps.Copy(mods["devices"], switchModule(nil, appScope{}))
	if mods["traffic"] == nil {
		mods["traffic"] = testTrafficModule(nil, "")
	}
	mutates := func(full string, args json.RawMessage) bool {
		module, name, _ := strings.Cut(full, ".")
		return changesOutside(mods[module][name], full, args)
	}
	p := takes.NewPlayer(t, mode, mutates)
	for module, m := range mods {
		for name, f := range m {
			if f.Call == nil || takes.Local(module) {
				continue
			}
			f.Call = playedCall(p, module+"."+name)
			m[name] = f
		}
	}
	data, gone := s.testData()
	defer gone()
	storage, cleared := s.testStorage()
	defer cleared()
	mods["db"], mods["storage"], mods["kv"] = data, storage, testModules(nil)["kv"]
	mods["settings"] = fixedSettings(t.Settings)
	params := t.Params
	if len(params) == 0 {
		params = json.RawMessage("{}")
	}
	env := scripthost.Env{
		Modules: nameCalls(mods, false), Granted: []string{"*"}, Now: p.Now, Rand: takeRandom(t.Ref), Limits: scripthost.Limits{Timeout: testTimeout}, Slug: slug,
		Run: &scripthost.Run{
			Checkpoint: func(_ context.Context, cp scripthost.Checkpoint) (json.RawMessage, error) {
				return played(p.Next(tapeCheck, cp.Name, nil))
			},
			Begin: func(_ context.Context, name string) (json.RawMessage, bool, error) {
				res, skip := p.Skips(name)
				return res, skip, nil
			},
		},
	}
	out, err := s.host.Call(ctx, files, "index.ts", fn, params, true, env)
	if err != nil {
		err = errors.New(truncate(problemText(err), 500))
	}
	return p.End(out, err)
}

// takeRandom gives the same numbers in every replay of a function, and no function can tell them from chance by looking.
func takeRandom(ref string) func() float64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(ref))
	r := rand.New(rand.NewPCG(h.Sum64(), 1)) //nolint:gosec // a replay has to be repeatable
	var mu sync.Mutex
	return func() float64 {
		mu.Lock()
		defer mu.Unlock()
		return r.Float64()
	}
}

func playedCall(p *takes.Player, full string) func(context.Context, []any) (any, error) {
	return func(_ context.Context, a []any) (any, error) {
		args, err := json.Marshal(a)
		if err != nil {
			return nil, errArgs
		}
		return played(p.Next(tapeCall, full, args))
	}
}

func played(c takes.Call, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	if len(c.Error) > 0 {
		var e TapeError
		if json.Unmarshal(c.Error, &e) != nil {
			return nil, errArgs
		}
		return nil, e.err()
	}
	if len(c.Result) == 0 {
		return json.RawMessage("null"), nil
	}
	return c.Result, nil
}

// changesOutside says whether a call changes something outside Popcan. A request that is no plain read does, also from the server.
func changesOutside(f scripthost.Func, full string, args json.RawMessage) bool {
	if f.Mutates {
		return true
	}
	var a []any
	if json.Unmarshal(args, &a) != nil {
		return false
	}
	if full == "http.fetch" {
		o, err := fetchArgs(a)
		return err == nil && fetch.Changes(o.Method)
	}
	return f.Changes != nil && f.Changes(a)
}

func fixedSettings(values json.RawMessage) scripthost.Module {
	var set map[string]any
	_ = json.Unmarshal(values, &set)
	return scripthost.Module{"get": {Call: func(_ context.Context, a []any) (any, error) {
		name, err := str(a, 0)
		return set[name], err
	}}}
}
