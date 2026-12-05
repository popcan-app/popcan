package page

import (
	"math"
	"strconv"
	"strings"
)

const (
	DefaultLimit = 50
	MaxLimit     = 200
)

type Cursor struct {
	At int64
	ID string
}

func Start() Cursor { return Cursor{At: math.MaxInt64, ID: ""} }

func StartAsc() Cursor { return Cursor{At: math.MinInt64, ID: ""} }

func (c Cursor) String() string { return strconv.FormatInt(c.At, 36) + "." + c.ID }

func Parse(s string) (Cursor, bool) {
	if s == "" {
		return Start(), true
	}
	if len(s) > 128 {
		return Cursor{}, false
	}
	at, id, ok := strings.Cut(s, ".")
	if !ok || id == "" {
		return Cursor{}, false
	}
	n, err := strconv.ParseInt(at, 36, 64)
	if err != nil {
		return Cursor{}, false
	}
	for _, r := range id {
		if r <= ' ' || r > '~' {
			return Cursor{}, false
		}
	}
	return Cursor{At: n, ID: id}, true
}

func Limit(n int) int {
	switch {
	case n <= 0:
		return DefaultLimit
	case n > MaxLimit:
		return MaxLimit
	}
	return n
}
