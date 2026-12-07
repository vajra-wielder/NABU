//go:build windows

package sysutil

import "syscall"

// kernel32 is the Windows library most calls of this package are in.
var kernel32 = syscall.NewLazyDLL("kernel32.dll")
