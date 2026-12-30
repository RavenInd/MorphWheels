//go:build ignore

// Run with the host Go toolchain from the repository root.
package main

import (
	"fmt"
	"log"
	"path/filepath"

	"example.com/gachiduo/internal/bundle"
)

func main() {
	digest, err := bundle.Digest(func(name string) string {
		switch filepath.Ext(name) {
		case ".md", ".txt":
			return name
		}
		return filepath.Join("dist", name)
	})
	if err != nil {
		log.Fatal(err)
	}
	previous := bundle.Previous(bundle.Current - 1)
	if previous == "" || previous == digest {
		log.Fatal("invalid preview history")
	}
	fmt.Println(digest, previous)
}
