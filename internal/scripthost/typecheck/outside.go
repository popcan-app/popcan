package typecheck

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/scripthost"
)

const outsideMessage = "An import, a reference or a declared module may only name files of this code. Write the path from this file, without going out of its folder."

const between = "(?:\\s|\\(|//[^\\n\\r\\x{2028}\\x{2029}]*|/\\*(?s:.*?)\\*/)*"

var (
	// named is every place where the compiler looks for a file by a name in the code. It finds more than the compiler does, never less:
	// words in texts and comments count, too.
	named = []*regexp.Regexp{
		regexp.MustCompile("(?:^|[^.\\w$])(?:from|import|require|module)" + between + "[\"'`]([^\"'`\\n]*)"),
		regexp.MustCompile("(?i)<(?:reference|amd-[a-z]+)[^>\\n]*?(?:path|types|lib|name)\\s*=\\s*[\"']([^\"'\\n]*)"),
		regexp.MustCompile("@jsx[A-Za-z]*\\s+([^\\s*]+)"),
	}
	letter = regexp.MustCompile(`\\u(?:\{0*([0-9a-fA-F]{1,6})\}|([0-9a-fA-F]{4}))`)
)

// outside finds names of files that are not below the folder that is checked. The compiler would read them, and its messages
// would show what is in them.
func outside(files map[string]string) []scripthost.Problem {
	var out []scripthost.Problem
	for name, src := range files {
		if strings.HasPrefix(name, ".popcan/") || path.Ext(name) == ".json" {
			continue
		}
		for _, text := range []string{src, unescaped(src)} {
			for _, re := range named {
				for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
					if leaves(name, text[m[2]:m[3]]) {
						line := 1 + strings.Count(text[:m[2]], "\n")
						out = append(out, scripthost.Problem{File: name, Line: line, Column: 1, Severity: scripthost.SeverityError, Message: outsideMessage})
					}
				}
			}
		}
	}
	return slices.Compact(scripthost.SortProblems(out))
}

func leaves(from, spec string) bool {
	if strings.ContainsRune(spec, '\\') || strings.HasPrefix(spec, "/") || strings.Contains(spec, "://") || strings.HasPrefix(spec, "file:") {
		return true
	}
	if !strings.HasPrefix(spec, ".") {
		return slices.Contains(strings.Split(spec, "/"), "..")
	}
	at := path.Join(path.Dir(from), spec)
	return at == ".." || strings.HasPrefix(at, "../")
}

func unescaped(src string) string {
	return letter.ReplaceAllStringFunc(src, func(m string) string {
		n := rune(0)
		for _, c := range strings.ToLower(strings.Trim(m[2:], "{}")) {
			n = min(n*16+rune(strings.IndexRune("0123456789abcdef", c)), 0x110000)
		}
		return string(n)
	})
}
