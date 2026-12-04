//go:build windows

package posix

import "golang.org/x/sys/windows"

// HostYield gives the rest of the calling OS thread's time slice to another
// ready thread.
func HostYield() {
	windows.SleepEx(0, false)
}
