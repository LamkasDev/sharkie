package kernel

import (
	"sync"

	"github.com/LamkasDev/sharkie/cmd/emu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/LamkasDev/sharkie/cmd/structs"
	"github.com/gookit/color"
)

// hostRangeClaimable reports whether a guest mapping may take the requested range;
// logging requests that would overlap emulator memory. A null address leaves placement to the allocator and is always claimable.
func hostRangeClaimable(function string, address uintptr, size uint64) bool {
	if address == 0 || structs.GlobalMemoryManager.IsHostRangeClaimable(address, uintptr(size)) {
		return true
	}
	logger.Printf("%-132s %s refused address %s (length=%s); the range holds emulator memory.\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint(function),
		color.Yellow.Sprintf("0x%X", address),
		color.Yellow.Sprintf("0x%X", size),
	)

	return false
}

// virtualPlacementMutex serializes guest address placement (hint checks, free
// range searches) with the page-table update that claims the chosen range.
var virtualPlacementMutex sync.Mutex

// lowAddressLimit is where address hints stop being treated as low-memory requests;
// titles that hint below it keep pointers in 32 bits (LuaJIT without GC64 needs its memory below 2 GiB).
const lowAddressLimit = 0x100000000

// hintFallbackAddress picks the address for a non-fixed mapping whose hint could not be used;
// A low hint is honored by the nearest free range above it within the same 2 or 4 GiB window; other hints use the allocator.
func hintFallbackAddress(hint uintptr, length, alignment uint64) uintptr {
	if hint != 0 && hint < lowAddressLimit {
		limit := uintptr(lowAddressLimit)
		if hint < lowAddressLimit/2 {
			limit = lowAddressLimit / 2
		}
		step := uintptr(max(alignment, MemoryPageSize))
		size := uintptr((length + MemoryPageSize - 1) &^ (MemoryPageSize - 1))
		if address := structs.GlobalMemoryManager.FindFreeRange(hint, size, step, limit); address != 0 {
			return address
		}
	}

	return GlobalAllocator.GetNextAlignedAddress(alignment, length)
}
