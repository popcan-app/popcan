package takes

import (
	"bytes"
	"encoding/json"
	"path"
	"strings"
)

// Files cleans recorded data whole. In tests it changes only texts and numbers that occur in what was cleaned before, so a test
// asks for the stand-ins of what it asked for. Clean the takes first: they say on which day the data was recorded. Files that are
// neither are left out.
func (c *Cleaner) Files(files map[string]string) map[string]string {
	out := map[string]string{}
	for _, name := range sortedNames(files) {
		if IsData(name) && !IsTest(name) {
			c.order([]byte(files[name]))
			out[name] = c.data(name, files[name])
		}
	}
	c.words.only, c.moves.only = true, true
	defer func() { c.words.only, c.moves.only = false, false }()
	for name, text := range files {
		if IsTest(name) {
			out[name] = c.test(text)
		}
	}
	return out
}

func (c *Cleaner) data(name, text string) string {
	if path.Ext(name) == ".json" {
		if raw, err := c.rewrite([]byte(text), false); err == nil {
			var b bytes.Buffer
			if json.Indent(&b, raw, "", "  ") == nil {
				return b.String() + "\n"
			}
		}
	}
	return c.text(text, "", true)
}

func (c *Cleaner) test(src string) string {
	var b strings.Builder
	at := 0
	lexCode(src, func(t token) {
		if t.before == "from" || t.before == "import" || t.from < at {
			return
		}
		part := src[t.from:t.to]
		switch t.kind {
		case tokString:
			part = c.text(part, "", true)
		case tokNumber:
			if strings.Trim(part, "0123456789.") != "" {
				return
			}
			part = c.number(part, "")
		default:
			return
		}
		b.WriteString(src[at:t.from])
		b.WriteString(part)
		at = t.to
	})
	b.WriteString(src[at:])
	return b.String()
}
