//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "MorphWheels Perf measures Windows processes. Build with GOOS=windows GOARCH=amd64.")
	os.Exit(1)
}
