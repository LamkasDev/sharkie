package app_content

import (
	"fmt"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/emu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/app_content"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/fs"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

// 0x0000000000001650
// __int64 __fastcall sceAppContentGetAddcontInfoList(unsigned int, __int64, unsigned int, __int64)
func libSceAppContent_sceAppContentGetAddcontInfoList(serviceLabel uint32, listPtr uintptr, listNum uint32, hitNumPtr *uint32) uintptr {
	if !GlobalAppContentInstance.IsInitialized {
		return AppContentErrorNotInitialized
	}
	if hitNumPtr == nil {
		logger.Printf("%-132s %s failed due to invalid hit number pointer.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceAppContentGetAddcontInfoList"),
		)
		return AppContentErrorParameter
	}

	// Without a list only report how many DLC there are.
	addcont := GlobalAppContentInstance.Addcont
	if listPtr == 0 {
		*hitNumPtr = uint32(len(addcont))
		return 0
	}
	count := min(int(listNum), len(addcont))
	list := unsafe.Slice((*AppContentAddcontInfo)(unsafe.Pointer(listPtr)), count)
	for i := range list {
		list[i] = addcont[i].Info
	}
	*hitNumPtr = uint32(count)

	logger.Printf("%-132s %s returned %d out of %d dlcs.\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceAppContentGetAddcontInfoList"),
		count,
		len(addcont),
	)
	return 0
}

// 0x0000000000001670
// __int64 __fastcall sceAppContentGetAddcontInfo(unsigned int, __int64, __int64)
func libSceAppContent_sceAppContentGetAddcontInfo(serviceLabel uint32, labelPtr *NpUnifiedEntitlementLabel, infoPtr *AppContentAddcontInfo) uintptr {
	addcont, result := findAddcont("sceAppContentGetAddcontInfo", labelPtr)
	if addcont == nil {
		return result
	}
	if infoPtr == nil {
		logger.Printf("%-132s %s failed due to invalid info pointer.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceAppContentGetAddcontInfo"),
		)
		return AppContentErrorParameter
	}
	*infoPtr = addcont.Info

	return 0
}

// 0x0000000000001690
// __int64 __fastcall sceAppContentAddcontMount(unsigned int, __int64, __int64)
func libSceAppContent_sceAppContentAddcontMount(serviceLabel uint32, labelPtr *NpUnifiedEntitlementLabel, mountPointPtr *AppContentMountPoint) uintptr {
	addcont, result := findAddcont("sceAppContentAddcontMount", labelPtr)
	if addcont == nil {
		return result
	}
	if mountPointPtr == nil {
		logger.Printf("%-132s %s failed due to invalid mount point pointer.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceAppContentAddcontMount"),
		)
		return AppContentErrorParameter
	}
	if !addcont.Addon.HasData {
		logger.Printf("%-132s %s failed mounting dlc with no data.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceAppContentAddcontMount"),
		)
		return AppContentErrorNotFound
	}

	// Mount at the first free /addcontN or reuse an existing mount.
	if addcont.MountPoint == "" {
		mountPoint := freeAddcontMountPoint()
		if mountPoint == "" {
			logger.Printf("%-132s %s failed due to no free mount points.\n",
				emu.GlobalModuleManager.GetCallSiteText(),
				color.Magenta.Sprint("sceAppContentAddcontMount"),
			)
			return AppContentErrorMountFull
		}
		source := addcont.Addon.Source
		if err := GlobalFilesystem.Fs.MountImage(GlobalFilesystem.GetUsablePath(mountPoint), addcont.Addon.FS, source.ImageDir, ""); err != nil {
			logger.Printf("%-132s %s failed mounting %s: %v.\n",
				emu.GlobalModuleManager.GetCallSiteText(),
				color.Magenta.Sprint("sceAppContentAddcontMount"),
				source.EntitlementLabel(),
				err,
			)
			return AppContentErrorNotFound
		}
		addcont.MountPoint = mountPoint
	}
	CStringFixed(mountPointPtr.Data[:], addcont.MountPoint)

	logger.Printf("%-132s %s mounted %s at %s.\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceAppContentAddcontMount"),
		color.Blue.Sprint(addcont.Addon.Source.EntitlementLabel()),
		color.Blue.Sprint(addcont.MountPoint),
	)
	return 0
}

// 0x00000000000016B0
// __int64 __fastcall sceAppContentAddcontUnmount(__int64)
func libSceAppContent_sceAppContentAddcontUnmount(mountPointPtr *AppContentMountPoint) uintptr {
	if !GlobalAppContentInstance.IsInitialized {
		return AppContentErrorNotInitialized
	}
	if mountPointPtr == nil {
		logger.Printf("%-132s %s failed due to invalid mount point pointer.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceAppContentAddcontUnmount"),
		)
		return AppContentErrorParameter
	}
	mountPoint := mountPointPtr.String()
	for _, addcont := range GlobalAppContentInstance.Addcont {
		if addcont.MountPoint != mountPoint {
			continue
		}
		if err := GlobalFilesystem.Fs.Unmount(GlobalFilesystem.GetUsablePath(mountPoint)); err != nil {
			logger.Printf("%-132s %s failed unmounting dlc that is not mounted.\n",
				emu.GlobalModuleManager.GetCallSiteText(),
				color.Magenta.Sprint("sceAppContentAddcontUnmount"),
			)
			return AppContentErrorNotMounted
		}
		addcont.MountPoint = ""

		return 0
	}

	logger.Printf("%-132s %s failed unmounting dlc that is not mounted.\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceAppContentAddcontUnmount"),
	)
	return AppContentErrorNotMounted
}

// 0x0000000000001700
// __int64 __fastcall sceAppContentGetEntitlementKey(unsigned int, __int64, __int64)
func libSceAppContent_sceAppContentGetEntitlementKey(serviceLabel uint32, labelPtr *NpUnifiedEntitlementLabel, keyPtr uintptr) uintptr {
	addcont, result := findAddcont("sceAppContentGetEntitlementKey", labelPtr)
	if addcont == nil {
		return result
	}
	if keyPtr == 0 {
		logger.Printf("%-132s %s failed due to invalid key pointer.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceAppContentGetEntitlementKey"),
		)
		return AppContentErrorParameter
	}

	// The real key comes from the license, which we cannot decrypt; games only check it exists.
	clear(unsafe.Slice((*byte)(unsafe.Pointer(keyPtr)), AppContentEntitlementKeySize))

	return 0
}

// 0x00000000000016C0
// __int64 __fastcall sceAppContentAddcontEnqueueDownload(unsigned int, __int64)
func libSceAppContent_sceAppContentAddcontEnqueueDownload(serviceLabel uint32, labelPtr *NpUnifiedEntitlementLabel) uintptr {
	if labelPtr == nil {
		logger.Printf("%-132s %s failed due to invalid label pointer.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceAppContentAddcontEnqueueDownload"),
		)
		return AppContentErrorParameter
	}

	// Installed DLC needs no download; anything else is not available.
	if GlobalAppContentInstance.FindAddcont(labelPtr.String()) != nil {
		return 0
	}

	logger.Printf("%-132s %s failed due to unavailable dlc.\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceAppContentAddcontEnqueueDownload"),
	)
	return AppContentErrorDrmNoEntitlement
}

// findAddcont checks initialization and looks up the DLC a call names.
func findAddcont(name string, labelPtr *NpUnifiedEntitlementLabel) (*AppContentAddcont, uintptr) {
	if !GlobalAppContentInstance.IsInitialized {
		return nil, AppContentErrorNotInitialized
	}
	if labelPtr == nil {
		logger.Printf("%-132s %s failed due to invalid label pointer.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint(name),
		)
		return nil, AppContentErrorParameter
	}
	addcont := GlobalAppContentInstance.FindAddcont(labelPtr.String())
	if addcont == nil {
		logger.Printf("%-132s %s found no dlc %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint(name),
			color.Blue.Sprint(labelPtr.String()),
		)
		return nil, AppContentErrorDrmNoEntitlement
	}

	return addcont, 0
}

// freeAddcontMountPoint returns the first /addcontN not in use, or "" when all are.
func freeAddcontMountPoint() string {
	for i := range AppContentMaxAddcontMounts {
		mountPoint := fmt.Sprintf("/addcont%d", i)
		if !addcontMountPointUsed(mountPoint) {
			return mountPoint
		}
	}

	return ""
}

// addcontMountPointUsed reports whether a DLC is mounted at mountPoint.
func addcontMountPointUsed(mountPoint string) bool {
	for _, addcont := range GlobalAppContentInstance.Addcont {
		if addcont.MountPoint == mountPoint {
			return true
		}
	}

	return false
}
