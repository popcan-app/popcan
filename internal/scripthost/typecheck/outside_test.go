package typecheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func TestNoFileOutsideIsRead(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	for name, text := range map[string]string{"config.json": `{"PLANTED":1}`, "keys.ts": `export const token = "PLANTED" as const`} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	wd, _ := os.Getwd()
	bin := Find("", wd)
	up := strings.Repeat("../", 20) + strings.TrimPrefix(home, "/")
	for _, line := range []string{
		`const x: typeof import("` + home + `/config.json") = 1`,
		`const x: typeof import("` + up + `/config.json") = 1`,
		`const x: typeof import(/* " */ "` + up + `/keys.ts").token = 1`,
		"const x: typeof import( // it's\n\"" + up + "/keys.ts\").token = 1",
		`const x: typeof import("\x2e\x2e/` + up + `/keys.ts").token = 1`,
		`const x: typeof imp\u006frt("` + up + `/keys.ts").token = 1`,
		`const x: typeof import("popcan/` + up + `/keys.ts").token = 1`,
		`import { token } from "` + up + `/keys"; const x: 1 = token`,
		`import y = require("` + up + `/keys"); const x: 1 = y.token`,
		`export * from '` + up + `/keys'; const x: string = 1`,
		`declare module "` + up + `/keys" { export const token: 1 }`,
		`/// <reference path="` + home + `/keys.ts" />`,
		"/** @jsxImportSource " + home + " */\nexport const x: string = 1",
	} {
		files := scripthost.Files{"index.ts": "import { n } from \"./lib/n\"\nexport { n }\n" + line, "lib/n.ts": "import \"../index\"\nexport const n = 1"}
		if out := outside(files); len(out) == 0 || out[0].File != "index.ts" || out[0].Line < 3 && !strings.HasPrefix(line, "/") {
			t.Errorf("%s: %+v", line, out)
		}
		if bin == "" {
			continue
		}
		ps, err := (Checker{Bin: bin}).Check(t.Context(), files)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			if strings.Contains(p.Message, "PLANTED") {
				t.Errorf("%s: %s", line, p.Message)
			}
		}
	}
	good := scripthost.Files{"apps/a/index.ts": `import { a } from "../../shared/a"; import type { B } from "popcan"; const text = "from /a/b", u = "import", v = Array.from("/a/b")`, "shared/a.ts": "export const a = 1", "data.json": `{"from":"/etc"}`}
	if out := outside(good); len(out) > 0 {
		t.Errorf("%+v", out)
	}
}
