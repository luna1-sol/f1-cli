// Package clierr defines the errors that are shown to the user as they are.
package clierr

// Error is a failure with a message, and optionally what to do next.
type Error struct {
	Message  string
	Hint     string
	ExitCode int
}

func (e *Error) Error() string { return e.Message }

// New returns an error for a request that could not be fulfilled.
func New(message, hint string) *Error {
	return &Error{Message: message, Hint: hint, ExitCode: 1}
}

// Usage returns an error for a command that was written incorrectly.
func Usage(message, hint string) *Error {
	return &Error{Message: message, Hint: hint, ExitCode: 2}
}
