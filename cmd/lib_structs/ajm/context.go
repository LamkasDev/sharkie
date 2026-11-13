package ajm

import (
	"sync"

	"github.com/LamkasDev/sharkie/cmd/logger"
)

const maxInstances = 0x2FFF

// Context is an AJM context created by sceAjmInitialize.
// Batches are executed synchronously when started, so waits complete immediately.
type Context struct {
	lock       sync.Mutex
	registered [CodecMax]bool
	instances  map[uint32]*Instance
	nextIndex  uint32
	batches    map[uint32]bool // Started, not yet waited on. The value is true if cancelled.
	nextBatch  uint32
	warned     map[uint32]bool
}

var contextsLock sync.Mutex
var contexts = map[uint32]*Context{}
var nextContext uint32 = 1

// CreateContext creates a new context and returns its ID.
func CreateContext() uint32 {
	contextsLock.Lock()
	defer contextsLock.Unlock()
	id := nextContext
	nextContext++
	contexts[id] = &Context{
		instances: map[uint32]*Instance{},
		nextIndex: 1,
		batches:   map[uint32]bool{},
		nextBatch: 1,
		warned:    map[uint32]bool{},
	}

	return id
}

// GetContext returns a context by ID, or nil.
func GetContext(id uint32) *Context {
	contextsLock.Lock()
	defer contextsLock.Unlock()
	return contexts[id]
}

// ModuleRegister enables a codec in the context.
func (c *Context) ModuleRegister(codecType uint32) uint32 {
	c.lock.Lock()
	defer c.lock.Unlock()
	if codecType >= CodecMax {
		return ErrorInvalidParameter
	}
	if c.registered[codecType] {
		return ErrorCodecAlreadyRegistered
	}
	c.registered[codecType] = true

	return 0
}

// InstanceCreate creates a decoder instance and returns its ID.
func (c *Context) InstanceCreate(codecType uint32, flags uint64) (uint32, uint32) {
	c.lock.Lock()
	defer c.lock.Unlock()
	if codecType >= CodecMax {
		return 0, ErrorInvalidParameter
	}
	if flags&0x7 == 0 {
		return 0, ErrorWrongRevisionFlag
	}
	if !c.registered[codecType] {
		return 0, ErrorCodecNotRegistered
	}
	if codecType != CodecAt9Dec && !c.warned[codecType] {
		c.warned[codecType] = true
		logger.Printf("ajm: codec %d isn't implemented; its jobs will produce no audio.\n", codecType)
	}
	index := uint32(0)
	for i := uint32(0); i < maxInstances; i++ {
		candidate := (c.nextIndex+i-1)%maxInstances + 1
		if c.instances[candidate] == nil {
			index = candidate
			break
		}
	}
	if index == 0 {
		return 0, ErrorOutOfResources
	}
	c.nextIndex = index%maxInstances + 1
	c.instances[index] = newInstance(codecType, flags)

	return index | codecType<<instanceCodecShift, 0
}

// InstanceDestroy destroys a decoder instance.
func (c *Context) InstanceDestroy(id uint32) uint32 {
	c.lock.Lock()
	defer c.lock.Unlock()
	inst := c.instances[id&instanceIndexMask]
	if inst == nil {
		return ErrorInvalidInstance
	}
	inst.codec.close()
	delete(c.instances, id&instanceIndexMask)

	return 0
}

// BatchStart parses and executes a batch, returning its ID.
func (c *Context) BatchStart(addr uintptr, size uint32) (uint32, uint32) {
	if size&7 != 0 {
		return 0, ErrorMalformedBatch
	}
	jobs, ok := parseBatch(addr, size)
	if !ok {
		return 0, ErrorMalformedBatch
	}

	c.lock.Lock()
	defer c.lock.Unlock()
	for _, j := range jobs {
		if j.instance == InstanceStatistics {
			executeStatistics(j)
			continue
		}
		inst := c.instances[j.instance&instanceIndexMask]
		if inst == nil {
			logger.Printf("ajm: job for unknown instance 0x%X.\n", j.instance)
			continue
		}
		inst.execute(j)
	}
	id := c.nextBatch
	c.nextBatch++
	c.batches[id] = false

	return id, 0
}

// BatchWait waits for a batch to finish and releases it.
func (c *Context) BatchWait(id uint32) uint32 {
	c.lock.Lock()
	defer c.lock.Unlock()
	cancelled, ok := c.batches[id]
	if !ok {
		return ErrorInvalidBatch
	}
	delete(c.batches, id)
	if cancelled {
		return ErrorCancelled
	}

	return 0
}

// BatchCancel cancels a batch. Batches already ran, so this has no effect.
func (c *Context) BatchCancel(id uint32) uint32 {
	c.lock.Lock()
	defer c.lock.Unlock()
	if _, ok := c.batches[id]; !ok {
		return ErrorInvalidBatch
	}

	return 0
}
