package cond

import (
	"sync"
)

type CondWaitable struct {
	Mutex   sync.Mutex
	Waiters int32
	wait    chan struct{}
	queue   []*CondWaiter
}

// CondWaiter is one queued wait; Ch closes when the waiter is woken.
type CondWaiter struct {
	Ch chan struct{}
}

func NewCondWaitable() *CondWaitable {
	return &CondWaitable{
		wait: make(chan struct{}),
	}
}

// Broadcast wakes every waiter, queued or waiting on the shared channel.
func (cond *CondWaitable) Broadcast() {
	cond.Mutex.Lock()
	defer cond.Mutex.Unlock()
	close(cond.wait)
	cond.wait = make(chan struct{})
	for _, waiter := range cond.queue {
		close(waiter.Ch)
	}
	clear(cond.queue)
	cond.queue = cond.queue[:0]
}

// Signal wakes the oldest queued waiter. With no waiter the signal is lost,
// as for a pthread cond: code may rely on one wakeup per signal.
func (cond *CondWaitable) Signal() {
	cond.Mutex.Lock()
	defer cond.Mutex.Unlock()
	if len(cond.queue) == 0 {
		return
	}
	waiter := cond.queue[0]
	cond.queue[0] = nil
	cond.queue = cond.queue[1:]
	close(waiter.Ch)
}

// Enqueue registers a waiter that a later Signal or Broadcast wakes.
func (cond *CondWaitable) Enqueue() *CondWaiter {
	cond.Mutex.Lock()
	defer cond.Mutex.Unlock()
	waiter := &CondWaiter{Ch: make(chan struct{})}
	cond.queue = append(cond.queue, waiter)

	return waiter
}

// Remove withdraws a waiter that stopped waiting, reporting false when it
// was already woken and so consumed a signal.
func (cond *CondWaitable) Remove(waiter *CondWaiter) bool {
	cond.Mutex.Lock()
	defer cond.Mutex.Unlock()
	for i, queued := range cond.queue {
		if queued == waiter {
			cond.queue = append(cond.queue[:i], cond.queue[i+1:]...)

			return true
		}
	}

	return false
}

func (cond *CondWaitable) WaitChan() <-chan struct{} {
	cond.Mutex.Lock()
	defer cond.Mutex.Unlock()
	return cond.wait
}

func (cond *CondWaitable) WaitChanNoLock() <-chan struct{} {
	return cond.wait
}
