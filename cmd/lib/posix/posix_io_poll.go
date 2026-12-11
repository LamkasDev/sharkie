package posix

import (
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/emu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/fs"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/time"
)

// libScePosix_poll reports every open descriptor ready (emulated I/O never blocks),
// unknown ones as POLLNVAL and sleeps out the timeout when none are ready.
func libScePosix_poll(fdsPtr uintptr, nfds uint32, timeoutMs int32) int32 {
	if fdsPtr == 0 && nfds != 0 {
		emu.SetErrno(EFAULT)
		return ERR_PTRI
	}
	fds := unsafe.Slice((*Pollfd)(unsafe.Pointer(fdsPtr)), nfds)
	if ready := pollDescriptors(fds); ready != 0 || timeoutMs == 0 {
		return ready
	}
	// Nothing can become ready later, so a timed poll just waits it out.
	if timeoutMs > 0 {
		libScePosix_usleep(uint32(timeoutMs) * 1000)
		return 0
	}
	for {
		libScePosix_nanosleep(&Timestamp{Nanoseconds: PollIdleNanoseconds}, nil)
	}
}

// pollDescriptors fills revents for each entry and returns how many have events.
func pollDescriptors(fds []Pollfd) int32 {
	// Like FreeBSD regular files; always readable and writable, never out-of-band.
	const supported = POLLIN | POLLRDNORM | POLLOUT
	ready := int32(0)
	GlobalFilesystem.Lock.Lock()
	defer GlobalFilesystem.Lock.Unlock()
	for i := range fds {
		fds[i].Revents = 0
		if fds[i].Fd < 0 {
			continue
		}
		if _, ok := GlobalFilesystem.Descriptors[FileDescriptor(fds[i].Fd)]; !ok {
			fds[i].Revents = POLLNVAL
		} else {
			fds[i].Revents = fds[i].Events & supported
		}
		if fds[i].Revents != 0 {
			ready++
		}
	}

	return ready
}
