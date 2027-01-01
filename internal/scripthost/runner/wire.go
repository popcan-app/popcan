package runner

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/scripthost"
)

const (
	Version  = 2
	MaxFrame = 32 << 20

	maxItems  = 10_000
	maxPlaces = 3
)

var (
	errFrame = errors.New("runner: bad frame")
	errItems = fmt.Errorf("%w: too many items in an answer", scripthost.ErrTooLarge)
	errSize  = fmt.Errorf("%w: answer", scripthost.ErrTooLarge)
)

const (
	opDescribe = "describe"
	opCall     = "call"
	opTest     = "test"
	opLint     = "lint"
	opChecks   = "checks"
	opAnalyze  = "analyze"

	kindHost  = "host"
	kindNow   = "now"
	kindRand  = "rand"
	kindLog   = "log"
	kindStep  = "step"
	kindCheck = "checkpoint"
	kindBegin = "stepBegin"
	kindEnd   = "stepEnd"
	kindDone  = "done"
)

type limits struct {
	HostCalls   int `json:"hostCalls"`
	ValueBytes  int `json:"valueBytes"`
	SourceBytes int `json:"sourceBytes"`
	Files       int `json:"files"`
	LogLines    int `json:"logLines"`
}

type request struct {
	Version int                          `json:"version"`
	Op      string                       `json:"op"`
	Files   map[string]string            `json:"files"`
	Entry   string                       `json:"entry,omitempty"`
	Fn      string                       `json:"fn,omitempty"`
	Params  string                       `json:"params,omitempty"`
	Limits  limits                       `json:"limits"`
	Modules map[string][]string          `json:"modules,omitempty"`
	JS      map[string]map[string]string `json:"js,omitempty"`
	Now     bool                         `json:"now,omitempty"`
	Rand    bool                         `json:"rand,omitempty"`
	Run     bool                         `json:"run,omitempty"`
	Spec    *scripthost.LintSpec         `json:"spec,omitempty"`
	Slug    string                       `json:"slug,omitempty"`
	Layout  string                       `json:"layout,omitempty"`
	NPM     *npmRequest                  `json:"npm,omitempty"`
}

type npmRequest struct {
	Imports []string `json:"imports"`
	Code    string   `json:"code"`
}

type reply struct {
	Value  json.RawMessage `json:"value,omitempty"`
	Number float64         `json:"number,omitempty"`
	Skip   bool            `json:"skip,omitempty"`
	Err    *wireError      `json:"err,omitempty"`
}

// list is an array of at most maxItems: a frame of empty items would take many times its size in memory.
type list[T any] []T

func (l *list[T]) UnmarshalJSON(b []byte) error {
	*l = nil
	d := json.NewDecoder(bytes.NewReader(b))
	switch t, err := d.Token(); {
	case err != nil:
		return errFrame
	case t == nil:
		return nil
	case t != json.Delim('['):
		return errFrame
	}
	for d.More() {
		if len(*l) == maxItems {
			return errItems
		}
		var v T
		if err := d.Decode(&v); err != nil {
			return err
		}
		*l = append(*l, v)
	}
	return nil
}

type message struct {
	Kind      string                    `json:"kind"`
	Module    string                    `json:"module"`
	Fn        string                    `json:"fn"`
	Args      list[json.RawMessage]     `json:"args"`
	Level     string                    `json:"level"`
	Text      string                    `json:"text"`
	Label     string                    `json:"label"`
	Name      string                    `json:"name"`
	Soft      bool                      `json:"soft"`
	Opts      json.RawMessage           `json:"opts"`
	File      string                    `json:"file"`
	Line      int                       `json:"line"`
	Failed    bool                      `json:"failed"`
	Value     json.RawMessage           `json:"value"`
	Meta      json.RawMessage           `json:"meta"`
	Functions list[scripthost.FnSpec]   `json:"functions"`
	Databases list[scripthost.Database] `json:"databases"`
	Settings  list[scripthost.Setting]  `json:"settings"`
	Outcomes  list[outcome]             `json:"outcomes"`
	Problems  list[scripthost.Problem]  `json:"problems"`
	Checks    list[scripthost.Check]    `json:"checks"`
	Err       *wireError                `json:"err"`
}

type place struct {
	File string `json:"file"`
	Line int    `json:"line"`
}

type outcome struct {
	Name       string      `json:"name"`
	OK         bool        `json:"ok"`
	Error      string      `json:"error"`
	Millis     int64       `json:"millis"`
	At         list[place] `json:"at"`
	Step       string      `json:"step"`
	Checkpoint string      `json:"checkpoint"`
}

// words is what a failed test says: what went wrong, where in the skill's own files, and how far it came.
func (o outcome) words() string {
	if o.OK {
		return ""
	}
	text := errtext.Plain(clip(o.Error, maxLine))
	places := make([]string, 0, maxPlaces)
	for _, p := range o.At[:min(len(o.At), maxPlaces)] {
		places = append(places, fmt.Sprintf("%s:%d", clip(p.File, maxLabel), max(p.Line, 1)))
	}
	if len(places) > 0 {
		text += "\nat " + places[0]
		if len(places) > 1 {
			text += ", from " + strings.Join(places[1:], ", ")
		}
	}
	var after []string
	if o.Step != "" {
		after = append(after, fmt.Sprintf("step %q", clip(o.Step, maxLabel)))
	}
	if o.Checkpoint != "" {
		after = append(after, fmt.Sprintf("checkpoint %q", clip(o.Checkpoint, scripthost.MaxCheckName)))
	}
	if len(after) > 0 {
		text += "\nafter " + strings.Join(after, " and ")
	}
	return text
}

type compileError struct {
	File     string                   `json:"file"`
	Messages list[string]             `json:"messages"`
	Problems list[scripthost.Problem] `json:"problems"`
}

type wireError struct {
	Text    string                      `json:"text"`
	Kinds   list[string]                `json:"kinds,omitempty"`
	Host    int                         `json:"host,omitempty"`
	Compile *compileError               `json:"compile,omitempty"`
	Check   *scripthost.CheckpointError `json:"check,omitempty"`
}

var kinds = []struct {
	name string
	err  error
}{
	{"compile", scripthost.ErrCompile},
	{"timeout", scripthost.ErrTimeout},
	{"capability", scripthost.ErrCapability},
	{"notFound", scripthost.ErrNotFound},
	{"script", scripthost.ErrScript},
	{"tooLarge", scripthost.ErrTooLarge},
	{"panic", scripthost.ErrPanic},
	{"pending", scripthost.ErrPending},
	{"badPath", scripthost.ErrBadPath},
	{"describe", scripthost.ErrDescribe},
	{"mutates", scripthost.ErrMutates},
	{"invalid", scripthost.ErrInvalid},
	{"checkpoint", scripthost.ErrCheckpoint},
}

const maxErrorText = 4 << 10

type scriptError struct {
	text string
	is   []error
}

func (e *scriptError) Error() string { return e.text }

func (e *scriptError) Unwrap() []error { return e.is }

func encodeError(err error, host int) *wireError {
	w := &wireError{Text: clip(err.Error(), maxErrorText), Host: host}
	for _, k := range kinds {
		if errors.Is(err, k.err) {
			w.Kinds = append(w.Kinds, k.name)
		}
	}
	return w
}

func decodeError(w *wireError) error {
	if w.Compile != nil {
		msgs := make([]string, 0, min(len(w.Compile.Messages), 5))
		for _, m := range w.Compile.Messages[:min(len(w.Compile.Messages), 5)] {
			msgs = append(msgs, scripthost.ProblemMessage(m))
		}
		return &scripthost.CompileError{File: clip(w.Compile.File, 200), Messages: msgs, Problems: cleanProblems(w.Compile.Problems)}
	}
	if c := w.Check; c != nil && c.Kind == scripthost.FailAssert {
		return &scripthost.CheckpointError{Name: clip(c.Name, scripthost.MaxCheckName), Kind: scripthost.FailAssert, Observed: c.Observed, File: clip(c.File, 200), Line: max(c.Line, 0)}
	}
	e := &scriptError{text: clip(w.Text, maxErrorText)}
	for _, k := range kinds {
		if slices.Contains(w.Kinds, k.name) {
			e.is = append(e.is, k.err)
		}
	}
	if len(e.is) == 0 {
		return fmt.Errorf("%w: %s", scripthost.ErrScript, e.text)
	}
	return e
}

func cleanProblems(ps []scripthost.Problem) []scripthost.Problem {
	ps = ps[:min(len(ps), scripthost.MaxProblems)]
	out := make([]scripthost.Problem, 0, len(ps))
	for _, p := range ps {
		if p.Severity != scripthost.SeverityWarning {
			p.Severity = scripthost.SeverityError
		}
		p.File, p.Line, p.Column, p.Message = clip(p.File, 200), max(p.Line, 1), max(p.Column, 1), scripthost.ProblemMessage(p.Message)
		out = append(out, p)
	}
	return out
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return string(bytes.ToValidUTF8([]byte(s[:n]), nil))
}

func writeFrame(w io.Writer, v any) error {
	var buf bytes.Buffer
	buf.Write(make([]byte, 4))
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return errFrame
	}
	b := buf.Bytes()
	if len(b)-4 > MaxFrame {
		return scripthost.ErrTooLarge
	}
	binary.BigEndian.PutUint32(b, uint32(len(b)-4))
	_, err := w.Write(b)
	return err
}

func readFrame(r io.Reader, v any, most int) error {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n > MaxFrame {
		return errFrame
	}
	if int(n) > most {
		return errSize
	}
	var buf bytes.Buffer
	if _, err := io.CopyN(&buf, r, int64(n)); err != nil {
		return err
	}
	switch err := json.Unmarshal(buf.Bytes(), v); {
	case err == nil:
		return nil
	case errors.Is(err, errItems):
		return errItems
	}
	return errFrame
}
