package cmd

import (
	"context"
	"errors"
	"os"
	"os/signal"
)

// exitStatus is an error that names the process's exit status: a verb that waits on a run exits 130 when Ctrl-C ends
// the wait (ranks 205 and 207, EXT-05), as a shell reports a process SIGINT ended.
type exitStatus struct {
	code int
	err  error
}

func (e *exitStatus) Error() string { return e.err.Error() }
func (e *exitStatus) Unwrap() error { return e.err }

// interrupted is the exit status of a wait Ctrl-C ended.
const interrupted = 130

// ExitCode is the process's exit status for what Execute returned: 0 for nil, the status an exitStatus names, else 1.
func ExitCode(err error) int {
	var s *exitStatus
	switch {
	case err == nil:
		return 0
	case errors.As(err, &s):
		return s.code
	default:
		return 1
	}
}

// waitContext is the context a verb waits on a run under: Ctrl-C ends it, and leaves the run going.
var waitContext = func(parent context.Context) (context.Context, context.CancelFunc) {
	return signal.NotifyContext(parent, os.Interrupt)
}
