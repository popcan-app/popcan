package skills_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

func TestTestDataStaysInTheScratchFolder(t *testing.T) {
	t.Parallel()
	for name, use := range map[string]func(t *testing.T, e env){
		"tests": func(t *testing.T, e env) {
			files := viewSkill(scripthost.Files{"db.test.ts": `import { db, storage } from "popcan"
import { test, expect } from "popcan/test"
test("rows and files", () => {
  db.exec("notes", "CREATE TABLE n(v TEXT)")
  storage.write("a.txt", "x")
  expect(db.query("notes", "SELECT count(*) FROM n").rows[0][0]).toBe(0)
})
`})
			if _, err := e.svc.Save(t.Context(), "shop", files, "x", "Agent"); err != nil {
				t.Fatal(err)
			}
			run, err := e.svc.Test(t.Context(), "shop")
			if err != nil || run.Error != "" || len(run.Results) != 1 || !run.Results[0].OK {
				t.Fatalf("%+v %v", run, err)
			}
		},
		"fixtures": func(t *testing.T, e env) {
			fx, err := skills.ParseFixture(cupsFixture)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.svc.DrawFixture(t.Context(), "cups", scripthost.Files{"index.tsx": *variant("", "").Files[0].Content}, fx); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "tmp")
			use(t, newEnvWith(t, func(d *skills.Deps) { d.Scratch = dir }))
			left, err := os.ReadDir(dir)
			if err != nil || len(left) != 0 {
				t.Fatal("not used or not cleared", left, err)
			}
		})
	}
}
