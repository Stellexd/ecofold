//go:build !linux

package main

import (
	"fmt"
	"os"
)

func run(options) int {
	fmt.Fprintln(os.Stderr, "ecofold-setup installs EcoFold on Linux only. On macOS, use the EcoFold app.")
	return 2
}
