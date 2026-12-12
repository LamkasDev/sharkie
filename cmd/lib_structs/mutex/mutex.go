package mutex

import "sync"

var (
	// MutexRepo maps guest addresses (uintptr) to host mutexes (*sync.Mutex).
	MutexRepo sync.Map

	// MutexLock serializes static mutex initialization in guest memory.
	MutexLock sync.Mutex
)

// GetMutex retrieves or creates Go sync.Mutex corresponding to a guest address.
func GetMutex(guestAddress uintptr) *sync.Mutex {
	if mutex, ok := MutexRepo.Load(guestAddress); ok {
		return mutex.(*sync.Mutex)
	}
	mutex, _ := MutexRepo.LoadOrStore(guestAddress, &sync.Mutex{})

	return mutex.(*sync.Mutex)
}
