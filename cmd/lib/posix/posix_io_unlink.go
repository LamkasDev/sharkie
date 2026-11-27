package posix

import (
	"github.com/LamkasDev/sharkie/cmd/emu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/fs"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

func Unlink(pathPtr Cstring) int32 {
	return libScePosix_unlink(pathPtr)
}

func libScePosix_unlink(pathPtr Cstring) int32 {
	path, ok := usablePathArgument(pathPtr, "unlink")
	if !ok {
		return ERR_PTRI
	}
	if GlobalFilesystem.IsDir(path) {
		logger.Printf("%-132s %s failed due to %s being a directory.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("unlink"),
			color.Blue.Sprint(path),
		)
		emu.SetErrno(EPERM)
		return ERR_PTRI
	}

	if err := GlobalFilesystem.Delete(path); err != nil {
		logger.Printf("%-132s %s failed due to unlink error on %s (%s).\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("unlink"),
			color.Blue.Sprint(path),
			err.Error(),
		)
		emu.SetErrno(FsToPosixError(err))
		return ERR_PTRI
	}

	if logger.LogFilesystem {
		logger.Printf("%-132s %s deleted %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("unlink"),
			color.Blue.Sprint(path),
		)
	}
	return 0
}

func Rename(oldPathPtr, newPathPtr Cstring) int32 {
	return libScePosix_rename(oldPathPtr, newPathPtr)
}

func libScePosix_rename(oldPathPtr, newPathPtr Cstring) int32 {
	oldPath, ok := usablePathArgument(oldPathPtr, "rename")
	if !ok {
		return ERR_PTRI
	}
	newPath, ok := usablePathArgument(newPathPtr, "rename")
	if !ok {
		return ERR_PTRI
	}

	if err := GlobalFilesystem.Rename(oldPath, newPath); err != nil {
		logger.Printf("%-132s %s failed due to rename error from %s to %s (%s).\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("rename"),
			color.Blue.Sprint(oldPath),
			color.Blue.Sprint(newPath),
			err.Error(),
		)
		emu.SetErrno(FsToPosixError(err))
		return ERR_PTRI
	}

	if logger.LogFilesystem {
		logger.Printf("%-132s %s renamed %s to %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("rename"),
			color.Blue.Sprint(oldPath),
			color.Blue.Sprint(newPath),
		)
	}
	return 0
}

// usablePathArgument validates a guest path argument and resolves it, setting
// errno and logging when it is null or empty.
func usablePathArgument(pathPtr Cstring, name string) (string, bool) {
	if pathPtr == nil {
		logger.Printf("%-132s %s failed due to invalid path pointer.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint(name),
		)
		emu.SetErrno(EFAULT)
		return "", false
	}
	rawPath := GoString(pathPtr)
	if len(rawPath) == 0 {
		logger.Printf("%-132s %s failed due to empty path.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint(name),
		)
		emu.SetErrno(ENOENT)
		return "", false
	}

	return GlobalFilesystem.GetUsablePath(rawPath), true
}
