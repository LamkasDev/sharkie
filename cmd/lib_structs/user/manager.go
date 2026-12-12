// Package user contains structs to manage PS4 users.
package user

import (
	"slices"
	"sync"

	"github.com/LamkasDev/sharkie/cmd/config"
)

var GlobalUserManager *UserManager

// UserManager keeps track of available users.
type UserManager struct {
	Users              map[UserId]*User
	UsersByPlayerIndex map[uint8]*User
	Lock               sync.Mutex
}

// NewUserManager creates one user per player slot, logged in per the config.
func NewUserManager() *UserManager {
	manager := &UserManager{
		Users:              map[UserId]*User{},
		UsersByPlayerIndex: map[uint8]*User{},
		Lock:               sync.Mutex{},
	}
	players := config.NewDefaultPlayers()
	if config.GlobalConfig != nil {
		players = config.GlobalConfig.Players
	}
	for slot, player := range players {
		user := NewSlotUser(slot, player.Name)
		user.LoggedIn = player.Enabled
		manager.AddUser(user)
	}

	return manager
}

// SyncPlayers applies changed player slots: names, and logins of enabled or
// disabled slots, which it returns as the users that logged in and out.
func (um *UserManager) SyncPlayers(players []config.PlayerConfig) (loggedIn []*User, loggedOut []*User) {
	um.Lock.Lock()
	defer um.Lock.Unlock()
	for slot, player := range players {
		user := um.UsersByPlayerIndex[uint8(slot+1)]
		if user == nil {
			continue
		}
		user.UserName = player.Name
		if player.Enabled && !user.LoggedIn {
			loggedIn = append(loggedIn, user)
		} else if !player.Enabled && user.LoggedIn {
			loggedOut = append(loggedOut, user)
		}
		user.LoggedIn = player.Enabled
	}

	return loggedIn, loggedOut
}

func (um *UserManager) AddUser(user *User) {
	um.Lock.Lock()
	defer um.Lock.Unlock()
	um.Users[user.UserId] = user
	um.UsersByPlayerIndex[user.PlayerIndex] = user
}

func (um *UserManager) GetUser(userId UserId) *User {
	um.Lock.Lock()
	defer um.Lock.Unlock()
	return um.Users[userId]
}

func (um *UserManager) GetUserByPlayerIndex(playerIndex uint8) *User {
	um.Lock.Lock()
	defer um.Lock.Unlock()
	return um.UsersByPlayerIndex[playerIndex]
}

func (um *UserManager) GetInitialUser() *User {
	return um.GetUserByPlayerIndex(1)
}

func (um *UserManager) GetLoggedInUsers() []*User {
	um.Lock.Lock()
	defer um.Lock.Unlock()
	var loggedInUsers []*User
	for _, user := range um.Users {
		if user.LoggedIn {
			loggedInUsers = append(loggedInUsers, user)
		}
	}
	slices.SortFunc(loggedInUsers, func(a, b *User) int {
		return int(a.PlayerIndex) - int(b.PlayerIndex)
	})

	return loggedInUsers
}

func SetupUserManager() {
	GlobalUserManager = NewUserManager()
}
