package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// unusedColumns is how many columns to leave free at the right. The classic
// console begins a new line as soon as one is full, so that the line break after
// it would leave an empty line.
const unusedColumns = 1

// enableANSI makes the Windows console interpret colour codes, and reports
// whether it can.
func enableANSI() bool {
	h := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		return false
	}
	return windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) == nil
}
