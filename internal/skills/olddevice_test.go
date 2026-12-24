package skills_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

const oldDeviceSkill = `import { fn, s, devices, artifacts } from "popcan"
export const meta = { name: "Old", app: "com.greenleaf.example", needs: ["devices", "devices.control", "artifacts", "apps:com.greenleaf.example"] }
export const open = fn({ why: "Open", needs: ["devices", "devices.control", "artifacts", "apps:com.greenleaf.example"], mutates: true, params: s.object({ device: s.optional(s.string()) }) }, ({ device = (devices as any).list()[0].id }: any) => {
  const d = devices as any
  d.launch(device, 0, "com.greenleaf.example")
  d.tap(device, 0, 5, 6)
  d.text(device, 0, "hello")
  ;(artifacts as any).screenshot("shot", device, 0)
  d.stop(device, "com.greenleaf.example")
  return [device, d.tree(device, 0) !== null, d.page(device, 0, "html").url !== ""]
})
`

func TestSkillsThatPassADeviceIDStillRun(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	if _, err := e.svc.Save(ctx, "com-greenleaf-example", scripthost.Files{"index.ts": strings.Replace(oldDeviceSkill, `"artifacts", "apps`, `"artifacts", "web", "apps`, 2)}, "Old", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, e.svc, "com-greenleaf-example")
	var first []string
	for params, id := range map[string]string{`{}`: "phone", `{"device":"pixel-1"}`: "pixel-1"} {
		before := len(e.devices.Log())
		out, err := e.svc.Call(ctx, owner, "com-greenleaf-example#open", []byte(params), skills.Hooks{RunID: "run_old"})
		if err != nil || string(out) != `["`+id+`",true,true]` {
			t.Fatalf("%s: %s %v", params, out, err)
		}
		log := e.devices.Log()[before:]
		if !slices.Contains(log, "tap 0 5,6") || !slices.Contains(log, "text 0 5") {
			t.Fatalf("%s: %v", params, log)
		}
		if first == nil {
			first = log
		} else if !slices.Equal(first, log) {
			t.Fatalf("the id changed what happened: %v, then %v", first, log)
		}
	}
}

func TestLaunchOfAnUndeclaredAppIsRefusedOnSave(t *testing.T) {
	t.Parallel()
	for name, call := range map[string]string{
		"without a device id": `devices.launch(0, "com.bank.example")`,
		"with a profile":      `devices.launch(0, "com.bank.example", { profile: 10 })`,
		"with a device id":    `(devices as any).launch("pixel-1", 0, "com.bank.example")`,
		"with a variable id":  `(devices as any).launch(String(1), 0, "com.bank.example")`,
	} {
		svc := newEnv(t).svc
		files := scripthost.Files{"index.ts": `import { fn, devices } from "popcan"
export const meta = { name: "Nav", app: "com.greenleaf.example", needs: ["devices.control", "apps:com.greenleaf.example"] }
export const open = fn({ why: "Open", needs: ["devices.control", "apps:com.greenleaf.example"], mutates: true }, () => ` + call + `)
`}
		_, err := svc.Save(t.Context(), "com-greenleaf-example", files, "Nav", "Owner")
		var apps *skills.AppsError
		if !errors.As(err, &apps) || apps.Problems[0].Message != `devices.launch: "com.bank.example" is not in meta.apps` {
			t.Errorf("%s: %v", name, err)
		}
	}
}
