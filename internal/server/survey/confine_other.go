//go:build !linux

package survey

import (
	"os"
	"time"
)

var begun = time.Now()

var itself = func() string { name, _ := os.Executable(); return name }()

// confine does nothing: only Linux is meant for a server that strangers can reach.
func confine(int64, int) error { return nil }

// Hide does nothing either.
func Hide() error { return nil }

// worked is the time since the start; only Linux says how much of it was work.
func worked() time.Duration { return time.Since(begun) }
