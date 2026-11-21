package translation

import (
	"runtime"

	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/LamkasDev/sharkie/cmd/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
)

// memorySyncWorker services guest page faults on GPU-tracked memory forever,
// on its own locked OS thread.
func (t *GpuTranslator) memorySyncWorker() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger.Printf("memory sync worker started.\n")
	for {
		req := structs.WaitForSyncRequest()
		if req.Addr == 0 {
			continue
		}
		if req.IsWrite {
			t.InvalidateMemory(req.Addr, SystemPageSize)
		} else {
			t.ReadMemory(req.Addr, SystemPageSize)
		}
		structs.CompleteSyncRequest()
	}
}

// ReadMemory services a CPU read fault by downloading GPU-modified images in
// the range on the download queue.
func (t *GpuTranslator) ReadMemory(address, size uintptr) bool {
	err := vulkan.RunWithCommandBuffer(t.handles.DownloadQueue, t.handles, func(commandBuffer *vulkan.VulkanCommandBuffer) {
		if err := t.downloadImagesInRange(address, size, commandBuffer); err != nil {
			panic(err)
		}
	}, t.currentGuestFrame)
	if err != nil {
		panic(err)
	}

	return true
}

// InvalidateMemory services a CPU write fault or guest mprotect by marking
// the images in the range CPU-modified.
func (t *GpuTranslator) InvalidateMemory(address, size uintptr) bool {
	t.markImagesCpuModified(address, size)

	return true
}

// markImagesCpuModified schedules re-upload of every image in the range.
func (t *GpuTranslator) markImagesCpuModified(address, size uintptr) {
	for _, group := range t.imageGroupsInRange(address, size) {
		group.MarkCpuModified(t.currentGuestFrame, address, size)
	}
}

// downloadImagesInRange records copies of GPU-modified images in the range
// back to guest memory.
func (t *GpuTranslator) downloadImagesInRange(address, size uintptr, commandBuffer *vulkan.VulkanCommandBuffer) error {
	for _, group := range t.imageGroupsInRange(address, size) {
		if !group.ShouldDownloadFromVkImage() {
			continue
		}
		if err := group.DownloadFromVkImage(t.handles, commandBuffer, t.GetLinearBuffer, t.currentGuestFrame); err != nil {
			return err
		}
	}

	return nil
}

// imageGroupsInRange returns each image group tracking a page of the range once.
func (t *GpuTranslator) imageGroupsInRange(address, size uintptr) []*vulkan.VulkanImageGroup {
	var groups []*vulkan.VulkanImageGroup
	end := address + size
	seen := map[uintptr]struct{}{}

	structs.GlobalMemoryManager.Lock.Lock()
	defer structs.GlobalMemoryManager.Lock.Unlock()
	for page := address >> SystemPageShift; (page << SystemPageShift) < end; page++ {
		tracked, ok := structs.GlobalMemoryManager.Pages[page]
		if !ok {
			continue
		}
		for _, resource := range tracked.Resources {
			if resource == nil {
				continue
			}
			group := resource.(*vulkan.VulkanImageGroup)
			if _, ok := seen[group.Address]; !ok {
				groups = append(groups, group)
				seen[group.Address] = struct{}{}
			}
		}
	}

	return groups
}
