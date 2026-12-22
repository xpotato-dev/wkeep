//go:build linux || darwin

package main

import "syscall"

// Use the OS's executable test rather than inspecting permission mode bits.
func mayExecute(path string) bool { return syscall.Access(path, 1) == nil }
