package np_manager

import "sync"

var GlobalNpManager *NpManager

type NpManager struct {
	AsyncRequests      map[uint32]struct{}
	NextAsyncRequestId uint32
	Lock               sync.RWMutex
}

func NewNpManager() *NpManager {
	return &NpManager{
		AsyncRequests:      map[uint32]struct{}{},
		NextAsyncRequestId: 1,
		Lock:               sync.RWMutex{},
	}
}

func SetupNpManager() {
	GlobalNpManager = NewNpManager()
}
