//go:build !linux

package folders

import "errors"

func Run(Job) Result { return Result{Error: word(errors.ErrUnsupported)} }
