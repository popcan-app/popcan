package scripthost_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
)

const spin = `import { fn } from "popcan"; export const spin = fn({ why: "Loop", needs: ["net"] }, () => { for (;;) {} })`

func TestHeapGuard(t *testing.T) {
	g := scripthost.NewHeapGuard(10, func() uint64 { return 100 })
	h := scripthost.New(nil, g)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			g.Check()
			time.Sleep(time.Millisecond)
		}
	}()
	_, err := h.Call(t.Context(), scripthost.Files{"index.ts": spin}, "index.ts", "spin", nil, false, scripthost.Env{})
	if !errors.Is(err, scripthost.ErrTooLarge) {
		t.Fatalf("err %v", err)
	}
}

func FuzzDescribe(f *testing.F) {
	f.Add(spin)
	f.Add("export const x = fn(")
	f.Add(`import {fn} from "popcan"; export const a = fn({needs: [1, {}]}, () => 1)`)
	h := scripthost.New(nil, nil)
	f.Fuzz(func(t *testing.T, src string) {
		_, _ = h.Describe(context.Background(), scripthost.Files{"index.ts": src}, "index.ts", scripthost.Env{Limits: scripthost.Limits{Timeout: time.Second}})
	})
}
