package save_data

import "github.com/LamkasDev/sharkie/cmd/lib_structs/user"

const (
	SaveDataEventUmountBackup = uint32(1)
	SaveDataErrorParameter    = uintptr(0x809F0000)
	SaveDataErrorNotFound     = uintptr(0x809F0008)
	SaveDataErrorInternal     = uintptr(0x809F000B)
)

type SaveDataEvent struct {
	Type      uint32
	ErrorCode uint32
	UserId    user.UserId
	_         [4]byte
	TitleId   [10]byte
	_         [6]byte
	DirName   SaveDataDirName
	Reserved  [40]byte
}
