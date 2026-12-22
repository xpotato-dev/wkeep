//go:build windows

package main

// executablePath already required a regular file with the exact git.exe basename.
func mayExecute(string) bool { return true }
