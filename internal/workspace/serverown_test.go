package workspace

import (
	"strings"
	"testing"
)

func TestNamesOfOwnFiles(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"nginx.conf", "conf.d/site one.conf", ".env.sample", ".config/app.toml", "a+b=c@d.txt", "bin/run"} {
		if err := CheckServerOwn(name); err != nil {
			t.Error(name, err)
		}
		if err := CheckPath("server/notes/files/" + name); err != nil {
			t.Error(name, err)
		}
	}
	for _, name := range []string{"", ".", "..", "../a", "a/../b", "/a", "a//b", "a/", "a\\b", "a:b", "a*", "a\nb", "caf\u00e9", ".git", ".git/config", "x/.gitmodules", "a/CLAUDE.md", "node_modules/x", "a.", "a ", strings.Repeat("a", MaxServerOwn+1)} {
		if err := CheckServerOwn(name); err == nil {
			t.Errorf("%q was taken", name)
		}
	}
}
