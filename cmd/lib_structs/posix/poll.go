package posix

// PollIdleNanoseconds is how long an infinite poll with nothing pollable sleeps per check.
const PollIdleNanoseconds = 100_000_000

type Pollfd struct {
	Fd      int32
	Events  int16
	Revents int16
}

const (
	POLLIN     = 0x0001
	POLLOUT    = 0x0004
	POLLNVAL   = 0x0020
	POLLRDNORM = 0x0040
)
