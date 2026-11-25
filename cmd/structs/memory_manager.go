package structs

import (
	"fmt"
	"slices"
	"sync"
	"syscall"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
)

type MemoryPage struct {
	Mapped    bool
	Reserved  bool
	Prot      uint32
	Resources []interface{}
}

type MemoryManager struct {
	Pages      map[uintptr]*MemoryPage
	VMAs       []VMA
	DirectVMAs []VMA
	Lock       sync.Mutex
}

var GlobalMemoryManager = &MemoryManager{
	Pages: make(map[uintptr]*MemoryPage),
	VMAs: []VMA{
		{Start: 0, End: ^uintptr(0), Mapped: false, Reserved: false, Prot: 0},
	},
	DirectVMAs: []VMA{
		{Start: 0, End: ^uintptr(0), Mapped: false, Reserved: false, Prot: 0},
	},
	Lock: sync.Mutex{},
}

func init() {
	posix.HookMap = func(addr uintptr, length uint64, prot int32) {
		GlobalMemoryManager.Map(addr, uintptr(length))
		GlobalMemoryManager.Protect(addr, uintptr(length), uint32(prot))
	}
	posix.HookMapDirect = func(addr uintptr, length uint64, offset uint64, memType int32, prot int32) {
		GlobalMemoryManager.MapDirect(addr, uintptr(length), offset, memType, uint32(prot))
	}
	posix.HookReserve = func(addr uintptr, length uint64) {
		GlobalMemoryManager.Reserve(addr, uintptr(length))
	}
	posix.HookUnmap = func(addr uintptr, length uintptr) {
		GlobalMemoryManager.Unmap(addr, length)
	}
	posix.HookProtect = func(addr uintptr, length uintptr, prot int32) {
		GlobalMemoryManager.Protect(addr, length, uint32(prot))
	}
	posix.HookAllocateDirect = func(offset uintptr, length uint64, memType int32) {
		GlobalMemoryManager.AllocateDirect(offset, uintptr(length), memType)
	}
	posix.HookName = func(addr uintptr, length uint64, name string) {
		GlobalMemoryManager.Name(addr, uintptr(length), name)
	}
}

func (m *MemoryManager) getPage(addr uintptr) *MemoryPage {
	pageAddr := addr >> posix.SystemPageShift
	if p, ok := m.Pages[pageAddr]; ok {
		return p
	}
	p := &MemoryPage{
		Resources: []interface{}{},
	}
	m.Pages[pageAddr] = p
	return p
}

// IsHostRangeClaimable reports whether a guest mapping may take the range;
// every page is either guest-owned or not mapped by the host process.
func (m *MemoryManager) IsHostRangeClaimable(address, size uintptr) bool {
	m.Lock.Lock()
	defer m.Lock.Unlock()

	return !m.hostOwnsRange(address, size)
}

// FindFreeRange returns the first address from start, stepping by step,
// whose range is free both in the guest's bookkeeping and on the host or 0
// when none fits below limit.
func (m *MemoryManager) FindFreeRange(start, size, step, limit uintptr) uintptr {
	start = (start + step - 1) &^ (step - 1)
	for address := start; address+size <= limit; address += step {
		if !m.IsAddressRangeFree(address, size) {
			continue
		}
		m.Lock.Lock()
		hostOwned := m.hostOwnsRange(address, size)
		m.Lock.Unlock()
		if !hostOwned {
			return address
		}
	}

	return 0
}

// hostOwnsRange reports whether the host maps any page of the range that the guest never touched; needs m.Lock.
func (m *MemoryManager) hostOwnsRange(address, size uintptr) bool {
	end := address + size
	for addr := address >> posix.SystemPageShift; (addr << posix.SystemPageShift) < end; addr++ {
		// Guest unmaps leave a PROT_NONE placeholder (FreeKernelMemory), so
		// any page the guest has touched stays guest territory.
		if _, ok := m.Pages[addr]; ok {
			continue
		}
		pageStart := max(addr<<posix.SystemPageShift, address)
		pageEnd := min((addr+1)<<posix.SystemPageShift, end)
		if isHostRangeMapped(pageStart, pageEnd-pageStart) {
			return true
		}
	}

	return false
}

func (m *MemoryManager) IsAddressRangeFree(address, size uintptr) bool {
	end := address + size
	m.Lock.Lock()
	defer m.Lock.Unlock()
	for addr := address >> posix.SystemPageShift; (addr << posix.SystemPageShift) < end; addr++ {
		if page, ok := m.Pages[addr]; ok && (page.Mapped || page.Reserved) {
			return false
		}
	}

	return true
}

func (m *MemoryManager) IsAddressRangeUnmapped(address, size uintptr) bool {
	end := address + size
	m.Lock.Lock()
	defer m.Lock.Unlock()
	for addr := address >> posix.SystemPageShift; (addr << posix.SystemPageShift) < end; addr++ {
		if page, ok := m.Pages[addr]; ok && page.Mapped {
			return false
		}
	}

	return true
}

func (m *MemoryManager) Reserve(address, size uintptr) {
	end := address + size
	m.Lock.Lock()
	for addr := address >> posix.SystemPageShift; (addr << posix.SystemPageShift) < end; addr++ {
		page := m.getPage(addr << posix.SystemPageShift)
		page.Reserved = true
	}
	m.updateVMA(address, end, func(v *VMA) {
		v.Reserved = true
	})
	m.Lock.Unlock()
}

func (m *MemoryManager) Name(address, size uintptr, name string) {
	end := address + size
	m.Lock.Lock()
	m.updateVMA(address, end, func(v *VMA) {
		v.Name = name
	})
	m.Lock.Unlock()
}

func (m *MemoryManager) Map(address, size uintptr) {
	end := address + size
	m.Lock.Lock()
	for addr := address >> posix.SystemPageShift; (addr << posix.SystemPageShift) < end; addr++ {
		page := m.getPage(addr << posix.SystemPageShift)
		page.Mapped = true
		page.Reserved = false
	}
	m.updateVMA(address, end, func(v *VMA) {
		v.Mapped = true
		v.Reserved = false
	})
	m.Lock.Unlock()
}

func (m *MemoryManager) MapDirect(address, size uintptr, offset uint64, memType int32, prot uint32) {
	end := address + size
	m.Lock.Lock()
	for addr := address >> posix.SystemPageShift; (addr << posix.SystemPageShift) < end; addr++ {
		page := m.getPage(addr << posix.SystemPageShift)
		page.Mapped = true
		page.Reserved = false
		page.Prot = prot
	}
	m.updateVMA(address, end, func(v *VMA) {
		v.Mapped = true
		v.Reserved = false
		v.IsDirect = true
		v.Offset = offset + uint64(v.Start-address)
		v.MemoryType = memType
		v.Prot = prot
	})
	m.Lock.Unlock()
}

func (m *MemoryManager) Unmap(address, size uintptr) {
	end := address + size
	m.Lock.Lock()
	for addr := address >> posix.SystemPageShift; (addr << posix.SystemPageShift) < end; addr++ {
		page := m.getPage(addr << posix.SystemPageShift)
		page.Mapped = false
		page.Reserved = false
	}
	m.updateVMA(address, end, func(v *VMA) {
		v.Mapped = false
		v.Reserved = false
		v.Prot = 0
		v.Name = ""
		v.MemoryType = 0
		v.IsDirect = false
	})
	m.Lock.Unlock()
}

func (m *MemoryManager) Protect(address, size uintptr, prot uint32) {
	end := address + size
	m.Lock.Lock()
	for addr := address >> posix.SystemPageShift; (addr << posix.SystemPageShift) < end; addr++ {
		page := m.getPage(addr << posix.SystemPageShift)
		page.Prot = prot
	}
	m.updateVMA(address, end, func(v *VMA) {
		v.Prot = prot
	})
	m.Lock.Unlock()
}

func (m *MemoryManager) UpdateTraps(address, size uintptr, protState int) {
	var sysProt int
	switch protState {
	case 0: // PROT_NONE
		sysProt = posix.PROT_NONE // 0
	case 1: // PROT_READ
		sysProt = posix.PROT_READ // 1
	case 2: // PROT_READ | PROT_WRITE
		sysProt = posix.PROT_READ | posix.PROT_WRITE // 3
	}

	// Initial uploads can mark an image synced before Track registers it. Only
	// arm pages the fault handler can service, and keep registration stable until
	// their protection changes finish. Include both ends of unaligned ranges.
	m.Lock.Lock()
	defer m.Lock.Unlock()
	var runStart, runSize uintptr
	flush := func() {
		if runSize == 0 {
			return
		}
		data := unsafe.Slice((*byte)(unsafe.Pointer(runStart)), runSize)
		if err := syscall.Mprotect(data, sysProt); err != nil {
			fmt.Printf("failed mprotect on %X (size %X): %v\n", runStart, runSize, err)
		}
		runSize = 0
	}
	end := address + size
	for addr := address >> posix.SystemPageShift; size != 0 && (addr<<posix.SystemPageShift) < end; addr++ {
		page, ok := m.Pages[addr]
		if !ok || len(page.Resources) == 0 {
			flush()
			continue
		}
		pageAddr := addr << posix.SystemPageShift
		cSetProtState(pageAddr, protState)
		if runSize == 0 {
			runStart = pageAddr
		}
		runSize += posix.SystemPageSize
	}
	flush()
}

func (m *MemoryManager) Track(address, size uintptr, resource interface{}) {
	end := address + size
	m.Lock.Lock()
	for addr := address >> posix.SystemPageShift; (addr << posix.SystemPageShift) < end; addr++ {
		pageAddr := addr << posix.SystemPageShift
		page := m.getPage(pageAddr)
		if !slices.Contains(page.Resources, resource) {
			page.Resources = append(page.Resources, resource)
		}
		cTrackPage(pageAddr, 0) // 0 = PROT_NONE, traps reads and writes
	}
	m.Lock.Unlock()
	m.UpdateTraps(address, size, 0)
}

func (m *MemoryManager) Untrack(address, size uintptr, resource interface{}) {
	end := address + size
	m.Lock.Lock()
	for addr := address >> posix.SystemPageShift; (addr << posix.SystemPageShift) < end; addr++ {
		pageAddr := addr << posix.SystemPageShift
		page := m.getPage(pageAddr)
		if i := slices.Index(page.Resources, resource); i >= 0 {
			page.Resources = slices.Delete(page.Resources, i, i+1)
		}
		if len(page.Resources) == 0 {
			cUntrackPage(pageAddr)
		}
	}
	m.Lock.Unlock()
}
