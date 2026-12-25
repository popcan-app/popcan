package typecheck

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func TestTypeCheckWithoutTheBinary(t *testing.T) {
	if _, err := (Checker{}).Check(context.Background(), scripthost.Files{"index.ts": "const a: number = 1"}); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := (Checker{Bin: "/nonexistent/tsc"}).Check(context.Background(), scripthost.Files{"index.ts": "1"}); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestTypeCheck(t *testing.T) {
	wd, _ := os.Getwd()
	bin := Find("", wd)
	if bin == "" {
		t.Skip("no TypeScript compiler in node_modules")
	}
	tc := Checker{Bin: bin, Decls: `declare module "popcan" { export function tap(x: number): void }`}
	cases := map[string]struct {
		files scripthost.Files
		want  []string
	}{
		"clean": {files: scripthost.Files{"index.ts": `import { tap } from "popcan"
import { n } from "./lib/n"
import data from "./fixtures/d.json"
tap(n + data.a)`, "lib/n.ts": "export const n = 1", "fixtures/d.json": `{"a": 2}`}},
		"pinned packages": {files: scripthost.Files{"index.tsx": `import { tap } from "popcan"
import { fetchWeatherApi } from "openmeteo"
import def from "@scope/pkg"
tap(fetchWeatherApi(def))`, "package.json": `{"dependencies":{"openmeteo":"1.2.3","@scope/pkg":"2.0.0"}}`}},
		"a skill pins nothing": {files: scripthost.Files{"index.ts": `import x from "openmeteo"
x()`, "package.json": `{"dependencies":{"openmeteo":"1.2.3"}}`}, want: []string{
			"index.ts:1:15 TS2307: Cannot find module 'openmeteo' or its corresponding type declarations.",
		}},
		"unpinned package": {files: scripthost.Files{"index.ts": `import x from "openmeteo"
x()`, "package.json": `{"dependencies":{"openmeteo":"^1.2.3"}}`}, want: []string{
			"index.ts:1:15 TS2307: Cannot find module 'openmeteo' or its corresponding type declarations.",
		}},
		"errors": {files: scripthost.Files{"index.ts": "import { tap } from \"popcan\"\nconst s: string = 1\ntap(\"x\")"}, want: []string{
			"index.ts:2:7 TS2322: Type 'number' is not assignable to type 'string'.",
			"index.ts:3:5 TS2345: Argument of type 'string' is not assignable to parameter of type 'number'.",
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			ps, err := tc.Check(context.Background(), c.files)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, p := range ps {
				got = append(got, p.File+":"+itoa(p.Line)+":"+itoa(p.Column)+" "+p.Message)
			}
			if len(got) != len(c.want) {
				t.Fatalf("got %q want %q", got, c.want)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Errorf("got %q want %q", got[i], c.want[i])
				}
			}
		})
	}
}

func itoa(n int) string {
	b := []byte{}
	for {
		b = append([]byte{byte('0' + n%10)}, b...)
		if n /= 10; n == 0 {
			return string(b)
		}
	}
}

func FuzzParseTypeErrors(f *testing.F) {
	f.Add([]byte("index.ts(1,2): error TS2322: Type 'a' is not assignable.\n  More text\n"))
	f.Add([]byte("x(9999999,1): warning TS1: \x00\xff"))
	f.Fuzz(func(t *testing.T, out []byte) {
		for _, p := range parseTypeErrors(out) {
			if p.Line < 1 || p.Column < 1 || len(p.Message) > scripthost.MaxProblemMessage+4 {
				t.Fatalf("%+v", p)
			}
		}
	})
}

func TestAPageWithoutTheTypesOfReactIsNotChecked(t *testing.T) {
	t.Parallel()
	exe := filepath.Join(t.TempDir(), "bin", "popcan")
	if dir := FindReact(exe, ""); dir != "" {
		t.Fatalf("found %s", dir)
	}
	if _, err := (Checker{Bin: exe}).CheckPage(t.Context(), "", ""); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	want := filepath.Join(filepath.Dir(exe), "..", "lib", "popcan", "types", "node_modules")
	types := filepath.Join(want, "@types", "react")
	if err := os.MkdirAll(types, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(types, "index.d.ts"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if dir := FindReact(exe, ""); dir != want {
		t.Fatalf("found %q", dir)
	}
}
