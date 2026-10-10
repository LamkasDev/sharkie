// Package save_data contains structs to manage save data files.
package save_data

import (
	"fmt"
	"sync"
)

var GlobalSaveDataManager *SaveDataManager

// SaveDataManager keeps track of save mount slots.
type SaveDataManager struct {
	MountSlots [16]*SaveInstance
	Events     []SaveDataEvent
	Lock       sync.Mutex
}

func NewSaveDataManager() *SaveDataManager {
	return &SaveDataManager{
		MountSlots: [16]*SaveInstance{},
		Lock:       sync.Mutex{},
	}
}

func (sdm *SaveDataManager) GetAvailableMountSlot(dirName string) (int, error) {
	sdm.Lock.Lock()
	defer sdm.Lock.Unlock()
	for slot, save := range sdm.MountSlots {
		if save != nil {
			if save.DirName == dirName {
				return -1, fmt.Errorf("save dir name %s already exists", dirName)
			}
			continue
		}
		return slot, nil
	}

	return -1, fmt.Errorf("no available save mount slot found")
}

func (sdm *SaveDataManager) Unmount(mountPoint string) error {
	sdm.Lock.Lock()
	defer sdm.Lock.Unlock()
	for slot, save := range sdm.MountSlots {
		if save == nil {
			continue
		}
		if save.MountPoint == mountPoint && save.Mounted() {
			if err := save.Unmount(); err != nil {
				return err
			}
			sdm.MountSlots[slot] = nil
			return nil
		}
	}

	return fmt.Errorf("no mounted save found")
}

func (sdm *SaveDataManager) GetSaveInstance(mountSlot int) *SaveInstance {
	sdm.Lock.Lock()
	defer sdm.Lock.Unlock()
	return sdm.MountSlots[mountSlot]
}

func (sdm *SaveDataManager) SetSaveInstance(mountSlot int, instance *SaveInstance) {
	sdm.Lock.Lock()
	defer sdm.Lock.Unlock()
	sdm.MountSlots[mountSlot] = instance
}

// UnmountWithBackup persists the mounted save and records the backup result.
// Completion can be polled immediately; it is published only after the copy.
func (sdm *SaveDataManager) UnmountWithBackup(mountPoint string) error {
	sdm.Lock.Lock()
	defer sdm.Lock.Unlock()
	for slot, save := range sdm.MountSlots {
		if save == nil || save.MountPoint != mountPoint || !save.Mounted() {
			continue
		}
		if err := save.Unmount(); err != nil {
			return err
		}
		sdm.MountSlots[slot] = nil
		event := SaveDataEvent{Type: SaveDataEventUmountBackup, UserId: save.UserId}
		copy(event.TitleId[:len(event.TitleId)-1], save.GameSerial)
		copy(event.DirName.Data[:len(event.DirName.Data)-1], save.DirName)
		if err := save.BackupToHost(); err != nil {
			event.ErrorCode = uint32(SaveDataErrorInternal)
		}
		sdm.Events = append(sdm.Events, event)

		return nil
	}

	return fmt.Errorf("no mounted save found")
}

func (sdm *SaveDataManager) PopEvent() (SaveDataEvent, bool) {
	sdm.Lock.Lock()
	defer sdm.Lock.Unlock()
	if len(sdm.Events) == 0 {
		return SaveDataEvent{}, false
	}
	event := sdm.Events[0]
	sdm.Events = sdm.Events[1:]

	return event, true
}

func SetupSaveDataManager() {
	GlobalSaveDataManager = NewSaveDataManager()
}
