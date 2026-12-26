package skills

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/textcap"
)

type HiddenError struct{ Problems []scripthost.Problem }

func (e *HiddenError) Error() string {
	p := e.Problems[0]
	return fmt.Sprintf("%s: %s:%d:%d: %s", ErrInvalid.Error(), p.File, p.Line, p.Column, p.Message)
}

func (e *HiddenError) Unwrap() error { return ErrInvalid }

func hiddenIn(files scripthost.Files) error {
	var out []scripthost.Problem
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if path.Ext(name) == ".json" {
			continue
		}
		out = append(out, hiddenInFile(name, files[name], scripthost.MaxProblems-len(out))...)
	}
	if len(out) == 0 {
		return nil
	}
	return &HiddenError{Problems: out}
}

func hiddenInFile(name, src string, limit int) []scripthost.Problem {
	var out []scripthost.Problem
	line, col := 1, 1
	var prev rune
	for i, r := range src {
		if len(out) >= limit {
			break
		}
		if r == '\n' || r == '\r' {
			if r == '\r' || prev != '\r' {
				line, col = line+1, 1
			}
			prev = r
			continue
		}
		if r >= utf8.RuneSelf && r != utf8.RuneError && (r != 0xfeff || i > 0) {
			next, _ := utf8.DecodeRuneInString(src[i+utf8.RuneLen(r):])
			if textcap.Hidden(prev, r, next) {
				out = append(out, scripthost.Problem{File: name, Line: line, Column: col, Severity: scripthost.SeverityError, Message: hiddenMessage(r)})
			}
		}
		col += utf16Len(r)
		prev = r
	}
	return out
}

func utf16Len(r rune) int {
	if r > 0xffff {
		return 2
	}
	return 1
}

func hiddenMessage(r rune) string {
	escape := fmt.Sprintf(`\u%04x`, r)
	if r > 0xffff {
		escape = fmt.Sprintf(`\u{%x}`, r)
	}
	return fmt.Sprintf("hidden character U+%04X: remove it or write it as %s", r, escape)
}
