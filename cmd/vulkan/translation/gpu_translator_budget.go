package translation

import (
	"github.com/LamkasDev/sharkie/cmd/logger"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	"github.com/gookit/color"
)

// Headroom a bind may need from each per-ring-work budget. When any budget
// has less left, the work recorded so far runs first and every budget
// starts over.
const (
	budgetDescriptorSetMargin      = 8
	budgetDetileSetMargin          = 256
	budgetUserDataMargin           = 4 * uint32(spirvStructs.UserDataSize)
	budgetAddressTranslationMargin = spirvStructs.AddressTranslationBufferSize / 64
	budgetImageTableMargin         = 1024
)

// resetBudgets rewinds the descriptor pools, detile pipelines, address
// translation blocks, image table and user data to their starts.
func (t *GpuTranslator) resetBudgets() {
	t.globalDescriptorPool.Reset(t.currentGuestFrame)
	vulkan.ResetDetilePipelines(t.currentGuestFrame)
	t.addressTranslationOffset = 0
	t.resetImageTable()
	t.lastImageTable.valid = false
	t.resetUserData()
}

// budgetsLow reports whether a budget may not fit the next bind.
func (t *GpuTranslator) budgetsLow() bool {
	frame := t.currentGuestFrame
	t.userDataBuffersMutex.Lock()
	userDataLeft := uint32(spirvStructs.UserDataBufferSize) - t.userDataWriteOffset
	t.userDataBuffersMutex.Unlock()

	return t.globalDescriptorPool.Remaining(frame) < budgetDescriptorSetMargin ||
		vulkan.DetilePoolsLow(frame, budgetDetileSetMargin) ||
		userDataLeft < budgetUserDataMargin ||
		spirvStructs.AddressTranslationBufferSize-t.addressTranslationOffset < budgetAddressTranslationMargin ||
		spirvStructs.ImageTableSize-t.imageTableCursor < budgetImageTableMargin
}

// maybeRewindBudgets runs the work recorded so far and rewinds the budgets
// when one runs low, so ring works with more draws than a budget holds
// keep translating. Like an early submission, it must be called only where
// the next commands rebind all state.
func (t *GpuTranslator) maybeRewindBudgets() {
	if !t.budgetsLow() {
		return
	}
	if t.commandBuffer != nil && !t.commandBuffer.HostOnly {
		t.EndCommandBuffer()
		t.StartCommandBuffer()
	}

	// Submit in order like an early submission, but wait for everything:
	// the rewound budgets are rewritten by the next binds.
	var batch []*vulkan.VulkanCommandBuffer
	for _, commandBuffer := range t.pendingCommandBuffers {
		if commandBuffer.Submitted {
			continue
		}
		if len(commandBuffer.Dependencies) != 0 {
			t.submitEarlyBatch(batch)
			batch = nil
			t.waitEarlyBatches()
			if !commandBuffer.CanSubmit(t.currentGuestFrame) {
				t.logBudgetRewindBlocked()

				return
			}
		}
		batch = append(batch, commandBuffer)
	}
	t.submitEarlyBatch(batch)
	t.waitEarlyBatches()
	t.earlySubmitCount = 0
	t.resetBudgets()
	if logger.LogRenderer {
		logger.Printf("[%s] rewound translation budgets in frame %d.\n", color.Blue.Sprint("GPU"), t.currentGuestFrame)
	}
}

// logBudgetRewindBlocked reports a rewind that waits on a dependency the
// rest of the ring work has to satisfy; the budgets then overflow as before.
func (t *GpuTranslator) logBudgetRewindBlocked() {
	if t.budgetRewindBlockedFrame == t.currentGuestFrame {
		return
	}
	t.budgetRewindBlockedFrame = t.currentGuestFrame
	logger.Printf("[%s] cannot rewind translation budgets in frame %d: pending work waits on a later command.\n",
		color.Red.Sprint("GPU"), t.currentGuestFrame)
}
