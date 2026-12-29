//go:build !unix

package pulse

func ownedRuntimeDir(string) bool { return true }

func userRuntimeSocket() string { return "" }
