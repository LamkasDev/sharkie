package net

import (
	"net/netip"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/emu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/net"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

// 0x00000000000047E0
// __int64 __fastcall sceNetErrnoLoc(__int64)
func libSceNet_sceNetErrnoLoc() uintptr {
	return emu.GetNetErrnoAddress()
}

// 0x00000000000037F0
// __int64 __fastcall sceNetGetMacAddress(__int64, unsigned int)
func libSceNet_sceNetGetMacAddress(addrPtr uintptr, flags int32) uintptr {
	if addrPtr == 0 {
		logger.Printf("%-132s %s failed due to invalid addr pointer.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceNetGetMacAddress"),
		)
		return 0x80410116
	}

	addr := (*[6]byte)(unsafe.Pointer(addrPtr))
	*addr = GlobalNetConnectionInstance.MacAddress

	if logger.LogMisc {
		logger.Printf("%-132s %s returned %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceNetGetMacAddress"),
			color.Yellow.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x", addr[0], addr[1], addr[2], addr[3], addr[4], addr[5]),
		)
	}

	return 0
}

var NextNetPoolId = uint32(0x1001)

// 0x0000000000001B90
// __int64 __fastcall sceNetPoolCreate(__int64, unsigned int, unsigned int)
func libSceNet_sceNetPoolCreate(name Cstring, size uint64, flags int32) uintptr {
	id := NextNetPoolId
	NextNetPoolId++

	logger.Printf("%-132s %s returned %s.\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceNetPoolCreate"),
		color.Yellow.Sprintf("0x%X", id),
	)
	return uintptr(id)
}

// 0x00000000000038D0
// __int64 __fastcall sceNetInetPton(__int64, __int64, __int64)
func libSceNet_sceNetInetPton(family uintptr, src Cstring, dst uintptr) uintptr {
	rawAddress := GoString(src)
	address, err := netip.ParseAddr(rawAddress)
	result := uintptr(1)
	switch {
	case family != NetFamilyInet && family != NetFamilyInet6:
		result = posix.ERR_PTR
	case err != nil || address.Zone() != "":
		result = 0
	case family == NetFamilyInet && address.Is4():
		*(*[4]byte)(unsafe.Pointer(dst)) = address.As4()
	case family == NetFamilyInet6 && address.Is6():
		*(*[16]byte)(unsafe.Pointer(dst)) = address.As16()
	default:
		result = 0
	}
	if logger.LogMisc {
		logger.Printf("%-132s %s parsed %s (family=%s, result=%s).\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceNetInetPton"),
			color.Blue.Sprint(rawAddress),
			color.Yellow.Sprintf("0x%X", family),
			color.Yellow.Sprintf("0x%X", result),
		)
	}

	return result
}

// 0x00000000000038C0
// __int64 sceNetInetNtop()
func libSceNet_sceNetInetNtop(family uintptr, src *byte, dst Cstring, size uint32) uintptr {
	return libSceNet_sceNetInetNtop_0(family, src, dst, size)
}

// 0x00000000000062D0
// __int64 __fastcall sceNetInetNtop_0(char *, unsigned __int8 *, __int64, unsigned int, __m128 _XMM0)
func libSceNet_sceNetInetNtop_0(family uintptr, src *byte, dst Cstring, size uint32) uintptr {
	var text string
	switch family {
	case NetFamilyInet:
		text = netip.AddrFrom4(*(*[4]byte)(unsafe.Pointer(src))).String()
	case NetFamilyInet6:
		text = netip.AddrFrom16(*(*[16]byte)(unsafe.Pointer(src))).String()
	default:
		emu.SetNetErrno(SCE_NET_EAFNOSUPPORT)
		return 0
	}
	if uint32(len(text)) >= size {
		logger.Printf("%-132s %s failed due to not enough space.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceNetInetNtop_0"),
		)
		emu.SetNetErrno(SCE_NET_ENOSPC)
		return 0
	}

	// Copy text to the buffer.
	CString(dst, text)
	if logger.LogMisc {
		logger.Printf("%-132s %s formatted %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceNetInetNtop"),
			color.Blue.Sprint(text),
		)
	}

	return uintptr(dst)
}
