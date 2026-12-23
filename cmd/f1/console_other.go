//go:build !windows

package main

// unusedColumns is how many columns to leave free at the right.
const unusedColumns = 0

// enableANSI reports whether the terminal interprets colour codes.
func enableANSI() bool { return true }
