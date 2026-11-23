package lib_structs

import (
	"fmt"
	"sync"

	. "github.com/LamkasDev/sharkie/cmd/lib_structs/cond"
	"github.com/gookit/color"
)

var (
	// EventFlagRepo maps handles to host event flags (*EventFlag).
	EventFlagRepo = map[uintptr]*EventFlag{}

	// EventFlagLock protects EventFlagRepo, so multiple threads can look up event flags safely.
	EventFlagLock sync.RWMutex

	NextEventFlagId = uintptr(1)
)

const (
	EVF_ATTR_TH_FIFO = 0x01
	EVF_ATTR_TH_PRIO = 0x02
	EVF_ATTR_SINGLE  = 0x10
	EVF_ATTR_MULTI   = 0x20

	EVF_WAITMODE_AND       = 0x01
	EVF_WAITMODE_OR        = 0x02
	EVF_WAITMODE_CLEAR_ALL = 0x10
	EVF_WAITMODE_CLEAR_PAT = 0x20

	EVF_NAME_MAX = 32
)

type EventFlag struct {
	Handle         uintptr
	Name           string
	Attributes     uint32
	CurrentPattern uint64
	InitialPattern uint64

	// Cond.Mutex guards the pattern and Waiters.
	Cond *CondWaitable

	// Waiters are the blocked waits in arrival order.
	Waiters []*EventFlagWaiter
}

// EventFlagWaiter is a blocked wait. A set that satisfies it applies its
// clear mode, stores the pattern it observed in Result and closes Done.
type EventFlagWaiter struct {
	Pattern uint64
	Mode    uint32
	Result  uint64
	Done    chan struct{}
}

func NewEventFlag(name string, attributes uint32, currentPattern, initialPattern uint64) *EventFlag {
	eventFlag := &EventFlag{
		Handle:         NextEventFlagId,
		Name:           name,
		Attributes:     attributes,
		CurrentPattern: currentPattern,
		InitialPattern: initialPattern,
		Cond:           NewCondWaitable(),
	}

	return eventFlag
}

func CreateEventFlag(name string, attributes uint32, currentPattern, initialPattern uint64) *EventFlag {
	EventFlagLock.Lock()
	defer EventFlagLock.Unlock()

	eventFlag := NewEventFlag(name, attributes, currentPattern, initialPattern)
	EventFlagRepo[eventFlag.Handle] = eventFlag
	NextEventFlagId++
	return eventFlag
}

func GetEventFlag(handle uintptr) *EventFlag {
	EventFlagLock.RLock()
	defer EventFlagLock.RUnlock()
	return EventFlagRepo[handle]
}

func DeleteEventFlag(handle uintptr) {
	EventFlagLock.Lock()
	defer EventFlagLock.Unlock()
	delete(EventFlagRepo, handle)
}

func CheckEventFlagCondition(current, wait uint64, mode uint32) bool {
	if (mode & EVF_WAITMODE_OR) != 0 {
		return (current & wait) != 0
	}

	return (current & wait) == wait
}

// ConsumeLocked applies a satisfied wait's clear mode and returns the
// pattern the wait observed. The caller holds Cond.Mutex.
func (eventFlag *EventFlag) ConsumeLocked(pattern uint64, mode uint32) uint64 {
	observed := eventFlag.CurrentPattern
	if (mode & EVF_WAITMODE_CLEAR_ALL) != 0 {
		eventFlag.CurrentPattern = 0
	}
	if (mode & EVF_WAITMODE_CLEAR_PAT) != 0 {
		eventFlag.CurrentPattern &= ^pattern
	}

	return observed
}

// ReleaseWaitersLocked releases queued waits whose condition holds, in
// arrival order, applying each one's clear before testing the next, as the
// kernel does within a set. The caller holds Cond.Mutex.
func (eventFlag *EventFlag) ReleaseWaitersLocked() {
	remaining := eventFlag.Waiters[:0]
	for _, waiter := range eventFlag.Waiters {
		if !CheckEventFlagCondition(eventFlag.CurrentPattern, waiter.Pattern, waiter.Mode) {
			remaining = append(remaining, waiter)
			continue
		}
		waiter.Result = eventFlag.ConsumeLocked(waiter.Pattern, waiter.Mode)
		close(waiter.Done)
	}
	clear(eventFlag.Waiters[len(remaining):])
	eventFlag.Waiters = remaining
}

// RemoveWaiterLocked drops a wait that gave up and reports whether it was
// still queued; false means a set already released it. The caller holds
// Cond.Mutex.
func (eventFlag *EventFlag) RemoveWaiterLocked(target *EventFlagWaiter) bool {
	for i, waiter := range eventFlag.Waiters {
		if waiter == target {
			eventFlag.Waiters = append(eventFlag.Waiters[:i], eventFlag.Waiters[i+1:]...)
			return true
		}
	}

	return false
}

func GetEventFlagName(eventFlag *EventFlag) string {
	if eventFlag.Name == "" {
		return color.Yellow.Sprintf("0x%X", eventFlag.Handle)
	}

	return color.Blue.Sprint(eventFlag.Name)
}

func CreateDefaultEventFlags(names []string) {
	for _, name := range names {
		CreateEventFlag(name, EVF_ATTR_TH_FIFO|EVF_ATTR_MULTI, 0, 0)
	}
}

func SetupEventFlags() {
	CreateDefaultEventFlags([]string{
		"SceBootStatusFlags",
		"SceSystemStateMgrInfo",
		"SceSystemStateMgrStatus",
		fmt.Sprintf("SceNpTusIpc_%08x", 1001),
		fmt.Sprintf("SceNpScoreIpc_%08x", 1001),
	})
}
