//go:build !linux

package iroh

import "syscall"

func sysProcAttr() *syscall.SysProcAttr { return nil }
