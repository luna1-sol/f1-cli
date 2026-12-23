//go:build !windows

package main

// enableANSI reports whether the terminal interprets colour codes.
func enableANSI() bool { return true }
