package worker

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"slices"

	"github.com/popcan-app/popcan/internal/scripthost"
)

const MaxFrame = 32 << 20

var (
	errFrame  = errors.New("worker: bad frame")
	errMemory = errors.New("worker: memory limit exceeded")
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
	kindDone  = "done"
	kindCheck = "checkpoint"
	kindBegin = "stepBegin"
	kindEnd   = "stepEnd"
)

type hostFunc struct {
	Need    string `json:"need,omitempty"`
	Mutates bool   `json:"mutates,omitempty"`
	JS      string `json:"js,omitempty"`
}

type request struct {
	Op      string                         `json:"op"`
	Files   map[string][]byte              `json:"files"`
	Entry   string                         `json:"entry,omitempty"`
	Fn      string                         `json:"fn,omitempty"`
	Params  []byte                         `json:"params,omitempty"`
	Mutates bool                           `json:"mutates,omitempty"`
	Limits  scripthost.Limits              `json:"limits"`
	Granted []string                       `json:"granted,omitempty"`
	Modules map[string]map[string]hostFunc `json:"modules,omitempty"`
	Now     bool                           `json:"now,omitempty"`
	Rand    bool                           `json:"rand,omitempty"`
	Log     bool                           `json:"log,omitempty"`
	Step    bool                           `json:"step,omitempty"`
	Run     bool                           `json:"run,omitempty"`
	Spec    *scripthost.LintSpec           `json:"spec,omitempty"`
}

type fromParent struct {
	Request *request        `json:"request,omitempty"`
	Value   json.RawMessage `json:"value,omitempty"`
	Nanos   int64           `json:"nanos,omitempty"`
	Number  float64         `json:"number,omitempty"`
	Skip    bool            `json:"skip,omitempty"`
	Err     *wireError      `json:"err,omitempty"`
}

type fromWorker struct {
	Kind        string                   `json:"kind"`
	Module      string                   `json:"module,omitempty"`
	Fn          string                   `json:"fn,omitempty"`
	Args        []json.RawMessage        `json:"args,omitempty"`
	Line        scripthost.Line          `json:"line,omitzero"`
	Label       string                   `json:"label,omitempty"`
	Value       json.RawMessage          `json:"value,omitempty"`
	Description *scripthost.Description  `json:"description,omitempty"`
	Outcomes    []scripthost.TestOutcome `json:"outcomes,omitempty"`
	Problems    []scripthost.Problem     `json:"problems,omitempty"`
	Checks      []scripthost.Check       `json:"checks,omitempty"`
	Checkpoint  *scripthost.Checkpoint   `json:"checkpoint,omitempty"`
	Failed      bool                     `json:"failed,omitempty"`
	Err         *wireError               `json:"err,omitempty"`
}

type compileError struct {
	File     string               `json:"file"`
	Messages []string             `json:"messages"`
	Problems []scripthost.Problem `json:"problems"`
}

type wireError struct {
	Text    string                      `json:"text"`
	Kinds   []int                       `json:"kinds,omitempty"`
	Host    int                         `json:"host,omitempty"`
	Compile *compileError               `json:"compile,omitempty"`
	Check   *scripthost.CheckpointError `json:"check,omitempty"`
}

var kinds = []error{
	scripthost.ErrCompile, scripthost.ErrTimeout, scripthost.ErrCapability, scripthost.ErrNotFound, scripthost.ErrScript,
	scripthost.ErrTooLarge, scripthost.ErrPanic, scripthost.ErrPending, scripthost.ErrBadPath, scripthost.ErrDescribe,
	scripthost.ErrMutates, scripthost.ErrInvalid, scripthost.ErrCheckpoint,
}

type relayed struct {
	text string
	is   []error
	host int
}

func (e *relayed) Error() string { return e.text }

func (e *relayed) Unwrap() []error { return e.is }

func encodeError(err error) *wireError {
	if err == nil {
		return nil
	}
	w := &wireError{Text: err.Error()}
	if r, ok := errors.AsType[*relayed](err); ok {
		w.Host = r.host
	}
	for i, k := range kinds {
		if errors.Is(err, k) {
			w.Kinds = append(w.Kinds, i)
		}
	}
	if ce, ok := errors.AsType[*scripthost.CompileError](err); ok {
		w.Compile = &compileError{File: ce.File, Messages: ce.Messages, Problems: ce.Problems}
	}
	if ce, ok := errors.AsType[*scripthost.CheckpointError](err); ok {
		c := *ce
		w.Check = &c
	}
	return w
}

func decodeError(w *wireError) error {
	if w == nil {
		return nil
	}
	if w.Compile != nil {
		return &scripthost.CompileError{File: w.Compile.File, Messages: w.Compile.Messages, Problems: w.Compile.Problems}
	}
	if w.Check != nil && w.Host == 0 {
		return w.Check
	}
	e := &relayed{text: w.Text, host: w.Host}
	for i, k := range kinds {
		if slices.Contains(w.Kinds, i) {
			e.is = append(e.is, k)
		}
	}
	return e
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

func readFrame(r io.Reader, v any) error {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n > MaxFrame {
		return errFrame
	}
	var buf bytes.Buffer
	if _, err := io.CopyN(&buf, r, int64(n)); err != nil {
		return err
	}
	if json.Unmarshal(buf.Bytes(), v) != nil {
		return errFrame
	}
	return nil
}
