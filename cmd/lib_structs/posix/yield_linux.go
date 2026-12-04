//go:build linux

package posix

import "golang.org/x/sys/unix"

// HostYield gives up the calling OS thread's CPU through a zero-length host
// sleep, which still waits out the thread's timer slack.
func HostYield() {
	_ = unix.Nanosleep(&unix.Timespec{}, nil)
}
