package scripthost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

var ErrCheckpoint = errors.New("scripthost: checkpoint failed")

const (
	FailUI     = "ui-timeout"
	FailApp    = "app"
	FailPage   = "page"
	FailFlow   = "flow-missing"
	FailStatus = "flow-status"
	FailShape  = "shape"
	FailSQL    = "sql"
	FailCode   = "code"
	FailAssert = "assert"
	FailReturn = "returns"

	MaxCheckName = 80
)

type CheckpointError struct {
	Name     string          `json:"name"`
	Kind     string          `json:"kind"`
	Expected json.RawMessage `json:"expected,omitempty"`
	Observed json.RawMessage `json:"observed,omitempty"`
	Hint     string          `json:"hint,omitempty"`
	Ms       int64           `json:"ms,omitempty"`
	File     string          `json:"file,omitempty"`
	Line     int             `json:"line,omitempty"`
}

func (e *CheckpointError) Error() string {
	at := ""
	if e.File != "" {
		at = fmt.Sprintf(" at %s:%d", e.File, e.Line)
	}
	return fmt.Sprintf("scripthost: checkpoint %q failed: %s%s", e.Name, e.Kind, at)
}

func (e *CheckpointError) Unwrap() []error { return []error{ErrCheckpoint, ErrScript} }

type Checkpoint struct {
	Name string          `json:"name"`
	Soft bool            `json:"soft,omitempty"`
	Opts json.RawMessage `json:"opts"`
	File string          `json:"file,omitempty"`
	Line int             `json:"line,omitempty"`
}

type Run struct {
	Checkpoint func(ctx context.Context, c Checkpoint) (json.RawMessage, error)
	Begin      func(ctx context.Context, name string) (result json.RawMessage, skip bool, err error)
	End        func(ctx context.Context, name string, result json.RawMessage, failed bool)
}
