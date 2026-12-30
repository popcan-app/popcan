package workspace_test

import (
	"maps"
	"testing"

	"github.com/popcan-app/popcan/internal/workspace"
)

func TestFilesOfAServerApp(t *testing.T) {
	t.Parallel()
	for p, want := range map[string]struct{ plan, ok bool }{
		"server/notes/compose.yaml":          {true, true},
		"server/notes/compose.override.yaml": {true, true},
		"server/notes/answers.json":          {true, true},
		"server/notes/NOTES.md":              {false, true},
		"server/notes/GUIDE.md":              {false, true},
		"server/notes/run.sh":                {},
		"server/notes/.env":                  {},
		"server/notes/AGENTS.md":             {},
		"server/notes/data/compose.yaml":     {},
		"server/Notes/compose.yaml":          {},
		"server/-x/compose.yaml":             {},
		"server/compose.yaml":                {},
	} {
		app, plan, ok := workspace.ServerFile(p)
		if plan != want.plan || ok != want.ok || ok && app != "notes" {
			t.Errorf("%s: %q %v %v", p, app, plan, ok)
		}
		if err := workspace.CheckPath(p); (err == nil) != want.ok {
			t.Errorf("%s: %v", p, err)
		}
		if notes := want.ok && !want.plan; workspace.Steers(p) != notes && p != "server/notes/AGENTS.md" {
			t.Errorf("%s steers: %v", p, !notes)
		}
	}
}

func FuzzParseAnswers(f *testing.F) {
	for _, s := range []string{"", `{"A":"b"}`, `{"A":1}`, `null`, `[]`, `{"A":"b","A":"c"}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		got, err := workspace.ParseAnswers(text)
		if err != nil {
			return
		}
		b, err := workspace.EncodeAnswers(got)
		if err != nil {
			t.Fatal(err)
		}
		if again, err := workspace.ParseAnswers(b); err != nil || !maps.Equal(got, again) {
			t.Fatalf("%q came back as %q: %v", got, again, err)
		}
	})
}

func TestNoOwnFileLiesWhereAgentsLookForDirections(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"a/CLAUDE.md", ".claude/settings.json", "x/.Agents/rules/a.md", "skills/a/SKILL.md", ".mcp.json"} {
		if workspace.CheckServerOwn(name) == nil {
			t.Error(name)
		}
	}
	for _, name := range []string{"claude.conf", ".config/mcp.json"} {
		if err := workspace.CheckServerOwn(name); err != nil {
			t.Error(err)
		}
	}
}
