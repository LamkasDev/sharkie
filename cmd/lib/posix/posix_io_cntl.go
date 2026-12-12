package posix

import (
	"github.com/LamkasDev/sharkie/cmd/emu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/fs"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

func Fcntl(fd FileDescriptor, op FileOperation, arg uintptr) int64 {
	return libScePosix_fcntl(fd, op, arg)
}

// libScePosix_fcntl gets or sets a descriptor's status flags; other operations are accepted as no-ops.
func libScePosix_fcntl(fd FileDescriptor, op FileOperation, arg uintptr) int64 {
	GlobalFilesystem.Lock.Lock()
	defer GlobalFilesystem.Lock.Unlock()
	file, ok := GlobalFilesystem.Descriptors[fd]
	if !ok {
		logger.Printf("%-132s %s failed due to unknown file descriptor %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("fcntl"),
			color.Yellow.Sprintf("0x%X", fd),
		)
		emu.SetErrno(EBADF)
		return ERR_PTRI
	}

	// Runtimes such as Mono read the access mode to decide whether a descriptor is writable.
	result := int64(0)
	switch op {
	case F_GETFL:
		result = int64(FileFlags(file.Flags) & FileStatusFlags)
	case F_SETFL:
		flags := FileFlags(file.Flags)&^FileSettableFlags | FileFlags(arg)&FileSettableFlags
		file.Flags = int(flags)
	case F_GETFD, F_SETFD:
		// Close-on-exec has no meaning without exec.
	default:
		logger.Printf("%-132s %s ignored unsupported operation %s on %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("fcntl"),
			color.Yellow.Sprintf("0x%X", op),
			color.Yellow.Sprintf("0x%X", file.Descriptor),
		)
	}

	if logger.LogFilesystem {
		logger.Printf("%-132s %s manipulated %s (op=%s, arg=%s, result=%s).\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("fcntl"),
			color.Yellow.Sprintf("0x%X", file.Descriptor),
			color.Yellow.Sprintf("0x%X", op),
			color.Yellow.Sprintf("0x%X", arg),
			color.Yellow.Sprintf("0x%X", result),
		)
	}
	return result
}
