package translation

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/config"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

// pipelineCacheSaveDelay batches the pipelines of a loading burst into one save.
const pipelineCacheSaveDelay = 10 * time.Second

// pipelineCacheStore keeps the driver's compiled guest pipelines in a
// per-game file, so later runs skip compilation. Large shaders take over a
// second each to compile, and the driver's own shader cache is shared by
// every application and size capped, so it may not keep them.
type pipelineCacheStore struct {
	once  sync.Once
	cache vk.PipelineCache
	path  string

	// The mutex orders saves with destruction; unsaved counts pipelines
	// created since the last save, and the first one schedules a save.
	mutex   sync.Mutex
	unsaved atomic.Int32
}

// pipelineCache returns the guest pipeline cache, loading the game's saved
// cache on first use, when the game's name is known.
func (t *GpuTranslator) pipelineCache() vk.PipelineCache {
	store := &t.pipelineCacheStore
	store.once.Do(func() {
		store.path = filepath.Join(config.GetGameCacheDir(), "pipelines.bin")
		data, _ := os.ReadFile(store.path)
		store.cache = createPipelineCache(t.handles, data)
		logger.Printf("Loaded pipeline cache (%d bytes) from %s.\n", len(data), store.path)
	})

	return store.cache
}

// createPipelineCache creates a pipeline cache seeded with data. The driver
// ignores data from another driver or device; on failure the cache starts
// empty, and without any cache pipelines are created uncached.
func createPipelineCache(handles *vulkan.VulkanHandles, data []byte) vk.PipelineCache {
	info := vk.PipelineCacheCreateInfo{SType: vk.StructureTypePipelineCacheCreateInfo}
	if len(data) > 0 {
		info.InitialDataSize = uint64(len(data))
		info.PInitialData = unsafe.Pointer(&data[0])
	}
	var cache vk.PipelineCache
	if vulkan.NewError(vk.CreatePipelineCache(handles.Device, &info, nil, &cache)) == nil {
		return cache
	}
	info.InitialDataSize, info.PInitialData = 0, nil
	if err := vulkan.NewError(vk.CreatePipelineCache(handles.Device, &info, nil, &cache)); err != nil {
		logger.Printf("Failed creating pipeline cache: %v.\n", err)

		return vk.NullPipelineCache
	}

	return cache
}

// notePipelineCreated schedules a save of the pipeline cache unless one is pending.
func (t *GpuTranslator) notePipelineCreated() {
	if t.pipelineCacheStore.unsaved.Add(1) == 1 {
		time.AfterFunc(pipelineCacheSaveDelay, t.savePipelineCache)
	}
}

// savePipelineCache writes the pipeline cache to the game's cache file.
// The temporary file and rename keep an interrupted save from leaving a
// truncated cache behind.
func (t *GpuTranslator) savePipelineCache() {
	store := &t.pipelineCacheStore
	store.mutex.Lock()
	defer store.mutex.Unlock()
	if store.cache == vk.NullPipelineCache {
		return
	}
	store.unsaved.Store(0)

	// Pipelines created between the size query and the read can grow the
	// data; the driver then returns the part that fits as VK_INCOMPLETE,
	// which is still a valid cache.
	var size uint64
	if err := vulkan.NewError(vk.GetPipelineCacheData(t.handles.Device, store.cache, &size, nil)); err != nil || size == 0 {
		return
	}
	data := make([]byte, size)
	result := vk.GetPipelineCacheData(t.handles.Device, store.cache, &size, unsafe.Pointer(&data[0]))
	if result != vk.Success && result != vk.Incomplete {
		logger.Printf("Failed reading pipeline cache: %v.\n", vulkan.NewError(result))

		return
	}

	// Replace the previous file only once the new one is complete.
	temporary := store.path + ".tmp"
	err := os.MkdirAll(filepath.Dir(store.path), 0755)
	if err == nil {
		err = os.WriteFile(temporary, data[:size], 0644)
	}
	if err == nil {
		err = os.Rename(temporary, store.path)
	}
	if err != nil {
		logger.Printf("Failed saving pipeline cache to %s: %v.\n", store.path, err)
	}
}

// destroyPipelineCache saves pending pipelines and destroys the cache.
func (t *GpuTranslator) destroyPipelineCache() {
	store := &t.pipelineCacheStore
	if store.unsaved.Load() > 0 {
		t.savePipelineCache()
	}
	store.mutex.Lock()
	defer store.mutex.Unlock()
	if store.cache != vk.NullPipelineCache {
		vk.DestroyPipelineCache(t.handles.Device, store.cache, nil)
		store.cache = vk.NullPipelineCache
	}
}
