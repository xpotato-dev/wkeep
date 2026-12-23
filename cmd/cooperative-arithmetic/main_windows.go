//go:build windows && amd64

package main

import (
	"github.com/xpotato-dev/wkeep/internal/cooperative"
	"os"
)

func main() { os.Exit(cooperative.FixedArithmeticWindows(os.Args[1:], os.Stdin, os.Stdout)) }
