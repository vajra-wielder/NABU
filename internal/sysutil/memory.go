package sysutil

// TotalMemory is the computer's memory in bytes, or 0 when not known
// (Windows and Linux say; small machines such as a Raspberry Pi with 1 GB
// run Linux).
func TotalMemory() int64 { return totalMemory() }
