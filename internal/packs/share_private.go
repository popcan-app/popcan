package packs

import (
	"encoding/json"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/takes"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	settingsFile = "settings.ts"
	hooksFile    = "tasks.ts"
	// noSecret stands where a secret was.
	noSecret = "example"
	noMail   = "somebody@example.org"
	noText   = "Example"

	minConstant  = 3
	minNumber    = 5
	maxConstants = 1000
	maxFinds     = 1000
)

var (
	settingName  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,39}$`)
	settingsHere = regexp.MustCompile(`export const (\w+)\s*=\s*defineSettings\(\s*\{`)
)

// private is what the owner decided about texts of their own.
type private struct {
	answers []FindAnswer
	// with has the stand-in of each text, the same one the takes get.
	with map[string]string
}

// written says whether people wrote a file. Data is cleaned whole, takes are made.
func written(p string) bool {
	return !takes.IsData(p) && !ofServer(p) || ofServer(p) && path.Base(p) == workspace.ComposeFile
}

func replaced(s, known, with string) string {
	at := takes.Places(s, known)
	slices.SortFunc(at, func(a, b [2]int) int { return a[0] - b[0] })
	var b strings.Builder
	last := 0
	for _, p := range at {
		if p[0] < last {
			continue
		}
		b.WriteString(s[last:p[0]] + with)
		last = p[1]
	}
	return b.String() + s[last:]
}

func withoutSecrets(s, kind string) string {
	// FindSecrets stops after some, so what is left is looked at again.
	for range 100 {
		was := s
		for _, f := range sketch.FindSecrets(s, "") {
			if f.Kind == kind && f.Value != "" {
				s = strings.ReplaceAll(s, f.Value, noSecret)
			}
		}
		if s == was {
			break
		}
	}
	return s
}

func (p *private) secrets(files map[string]string) {
	for _, a := range p.answers {
		if a.Kind != takes.KindSecret {
			continue
		}
		for at, s := range files {
			if written(at) || ofServer(at) && utf8.ValidString(s) {
				files[at] = withoutSecrets(s, a.Text)
			}
		}
	}
}

// chosen are the texts that go, the longest first, so that a name goes before a part of it.
func (p *private) chosen(do string) []FindAnswer {
	var out []FindAnswer
	for _, a := range p.answers {
		if a.Kind != takes.KindSecret && a.Do == do {
			out = append(out, a)
		}
	}
	slices.SortStableFunc(out, func(a, b FindAnswer) int { return len(b.Text) - len(a.Text) })
	return out
}

// spoken is the code as a cleaner may hear it: a text that goes must not protect itself in a take.
func (p *private) spoken(files map[string]string) map[string]string {
	out := maps.Clone(files)
	for _, a := range slices.Concat(p.chosen(doSetting), p.chosen(doReplace)) {
		for at, s := range out {
			if written(at) {
				out[at] = replaced(s, a.Text, "")
			}
		}
	}
	return out
}

func (p *private) learn(c *takes.Cleaner) {
	p.with = map[string]string{}
	for _, a := range slices.Concat(p.chosen(doSetting), p.chosen(doReplace)) {
		s := c.Text(a.Text)
		if len(takes.Places(s, a.Text)) > 0 || len(takes.FindPrivate(map[string]string{"text": s}, nil)) > 0 {
			if s = noText; strings.Contains(a.Text, "@") {
				s = noMail
			}
		}
		p.with[a.Text] = s
	}
}

// settings makes settings of texts in the code of one module, and answers what each stood for.
func (p *private) settings(m codeOf) (files map[string]string, values map[string]json.RawMessage) {
	files, values = maps.Clone(m.files), map[string]json.RawMessage{}
	for _, a := range p.chosen(doSetting) {
		name, own := settingsOf(files)
		if name == "" {
			continue
		}
		used := false
		for _, at := range slices.Sorted(maps.Keys(files)) {
			if ext := path.Ext(at); at == settingsFile || !takes.IsCode(at) || ext != ".ts" && ext != ".tsx" {
				continue
			}
			src, ok := asSetting(files[at], a.Text, name, a.Setting, at == hooksFile)
			if !ok {
				continue
			}
			used = true
			files[at] = importing(src, name, relative(path.Dir(at), strings.TrimSuffix(settingsFile, ".ts")))
		}
		if !used {
			continue
		}
		values[a.Setting], _ = json.Marshal(a.Text)
		line := "\n  " + a.Setting + ": { label: " + labelOf(a.Setting) + `, default: "", needed: true },`
		switch at := settingsHere.FindStringIndex(files[settingsFile]); {
		case !own:
			files[settingsFile] = "import { defineSettings } from \"popcan\"\n\nexport const settings = defineSettings({" + line + "\n})\n"
			files[m.EntryFile()] = strings.TrimRight(files[m.EntryFile()], "\n") + "\nexport { settings } from \"./settings\"\n"
		case !regexp.MustCompile(`\b` + a.Setting + `\s*:`).MatchString(files[settingsFile]):
			files[settingsFile] = files[settingsFile][:at[1]] + line + files[settingsFile][at[1]:]
		}
	}
	return files, values
}

// settingsOf is the name the settings of a module have. It is empty when its settings.ts has another form.
func settingsOf(files map[string]string) (name string, own bool) {
	s, ok := files[settingsFile]
	if !ok {
		return "settings", false
	}
	if m := settingsHere.FindStringSubmatch(s); m != nil {
		return m[1], true
	}
	return "", true
}

func labelOf(name string) string {
	var b strings.Builder
	for i, r := range name {
		switch {
		case r == '_':
			b.WriteByte(' ')
		case i > 0 && unicode.IsUpper(r):
			b.WriteString(" " + strings.ToLower(string(r)))
		case i == 0:
			b.WriteString(strings.ToUpper(string(r)))
		default:
			b.WriteRune(r)
		}
	}
	s, _ := json.Marshal(strings.TrimSpace(b.String()))
	return string(s)
}

// asSetting puts the setting where a text of the code has the known one, alone or inside a longer text.
func asSetting(src, known, settings, name string, hook bool) (string, bool) {
	var b strings.Builder
	last := 0
	get := settings + `.get("` + name + `")`
	takes.Lex(src, func(t takes.Token) {
		if t.Kind != takes.TokString || t.From < last+1 || t.To >= len(src) || t.Before == "from" || t.Before == "import" {
			return
		}
		text := src[t.From:t.To]
		if len(takes.Places(text, known)) == 0 {
			return
		}
		open, end := src[t.From-1], src[t.To]
		whole := open == end && strings.ContainsRune("\"'`", rune(open))
		switch {
		case whole && strings.EqualFold(strings.TrimSpace(text), strings.TrimSpace(known)):
			if hook {
				get = settings + `.ref("` + name + `")`
			}
			b.WriteString(src[last:t.From-1] + get)
			last = t.To + 1
		case hook:
		case whole && open != '`':
			b.WriteString(src[last:t.From-1] + "`" + replaced(strings.NewReplacer("`", "\\`", "${", "\\${").Replace(text), known, "${"+get+"}") + "`")
			last = t.To + 1
		default:
			b.WriteString(src[last:t.From] + replaced(text, known, "${"+get+"}"))
			last = t.To
		}
	})
	return b.String() + src[last:], last > 0
}

func importing(src, name, from string) string {
	if regexp.MustCompile(`import\s*\{[^}]*\b` + name + `\b[^}]*\}\s*from\s*["']` + regexp.QuoteMeta(from) + `["']`).MatchString(src) {
		return src
	}
	return "import { " + name + " } from \"" + from + "\"\n" + src
}

func (p *private) replace(files map[string]string) {
	for _, a := range slices.Concat(p.chosen(doSetting), p.chosen(doReplace)) {
		for at, s := range files {
			if written(at) {
				files[at] = replaced(s, a.Text, p.with[a.Text])
			}
		}
	}
}

// finds is what is still open in the files of a pack.
func (p *private) finds(files map[string]string, known []takes.Private, authors []packfile.Author) []takes.Find {
	texts := map[string]string{}
	for at, s := range files {
		if utf8.ValidString(s) {
			texts[at] = s
		}
	}
	out := []takes.Find{}
	for _, f := range takes.FindPrivate(texts, known) {
		fine := !f.Secret && slices.ContainsFunc(p.answers, func(a FindAnswer) bool { return a.Do == doFine && a.File == f.File && a.Text == f.Text })
		named := f.File == packfile.File && slices.ContainsFunc(authors, func(a packfile.Author) bool {
			return strings.EqualFold(a.GitHub, f.Text) || strings.EqualFold(a.Name, f.Text)
		})
		if !fine && !named && !slices.Contains(out, f) && len(out) < maxFinds {
			out = append(out, f)
		}
	}
	return out
}

// constants are the texts and long numbers of the code: they are public too, and nobody replaces them.
func constants(files map[string]string) []string {
	seen := map[string]bool{}
	for at, s := range files {
		if !takes.IsCode(at) || path.Ext(at) == ".json" {
			continue
		}
		takes.Lex(s, func(t takes.Token) {
			text := strings.TrimSpace(t.Text)
			long := utf8.RuneCountInString(text)
			if t.Before != "from" && t.Before != "import" && (t.Kind == takes.TokString && long >= minConstant || t.Kind == takes.TokNumber && long >= minNumber) {
				seen[text] = true
			}
		})
	}
	out := slices.Sorted(maps.Keys(seen))
	return append([]string{}, out[:min(len(out), maxConstants)]...)
}
