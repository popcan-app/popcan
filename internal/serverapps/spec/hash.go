package spec

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
)

const MaxPlan = 4 << 20

var ErrPlan = errors.New("spec: not a plan")

// Encode writes equal plans as equal bytes.
func Encode(p Plan) ([]byte, error) {
	b, err := json.Marshal(p)
	if err != nil || len(b) > MaxPlan {
		return nil, ErrPlan
	}
	return b, nil
}

func Decode(b []byte) (Plan, error) {
	var p Plan
	if len(b) > MaxPlan {
		return Plan{}, ErrPlan
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || p.App == "" {
		return Plan{}, ErrPlan
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return Plan{}, ErrPlan
	}
	if again, err := Encode(p); err != nil || !bytes.Equal(again, b) {
		return Plan{}, ErrPlan
	}
	return p, nil
}

// Hash is that of the plan as it is kept, also for one of WithSignIn or WithWays.
func Hash(p Plan) (string, error) {
	if p.kept != nil {
		p = *p.kept
	}
	b, err := Encode(p)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}
