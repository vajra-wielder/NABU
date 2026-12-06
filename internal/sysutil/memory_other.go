//go:build !windows

package sysutil

func totalMemory() int64 { return linuxMemory() }
