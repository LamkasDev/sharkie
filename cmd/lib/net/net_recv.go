package net

import "github.com/LamkasDev/sharkie/cmd/emu"

const (
	SCE_NET_EWOULDBLOCK       = 35
	SCE_NET_ENOSPC            = 28
	SCE_NET_EAFNOSUPPORT      = 47
	SCE_NET_ERROR_EWOULDBLOCK = 0x80410123
)

// 0x00000000000046B0
// __int64 sceNetRecvfrom()
func libSceNet_sceNetRecvfrom() uintptr {
	emu.SetNetErrno(SCE_NET_EWOULDBLOCK)
	return SCE_NET_ERROR_EWOULDBLOCK
}
