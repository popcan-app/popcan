package skills_test

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

func TestLaunchOfAnUndeclaredAppIsRefusedOnSave(t *testing.T) {
	t.Parallel()
	for name, call := range map[string]string{
		"as it is":       `devices.launch(0, "com.bank.example")`,
		"with a profile": `devices.launch(0, "com.bank.example", { profile: 10 })`,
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
