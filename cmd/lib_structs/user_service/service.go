package user_service

import (
	"github.com/LamkasDev/sharkie/cmd/config"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/user"
	fifo "github.com/foize/go.fifo"
)

var GlobalUserService *UserService

type UserService struct {
	EventQueue *fifo.Queue
}

func NewUserService() *UserService {
	return &UserService{
		EventQueue: fifo.NewQueue(),
	}
}

func SetupUserService() {
	GlobalUserService = NewUserService()
	for _, user := range GlobalUserManager.GetLoggedInUsers() {
		GlobalUserService.EventQueue.Add(UserServiceEvent{Type: UserServiceEventTypeLogin, UserId: user.UserId})
	}
}

// SyncPlayers applies changed player slots to a running game's users,
// queuing logout and login events for slots disabled or enabled.
func SyncPlayers(players []config.PlayerConfig) {
	if GlobalUserManager == nil || GlobalUserService == nil {
		return
	}
	loggedIn, loggedOut := GlobalUserManager.SyncPlayers(players)
	for _, user := range loggedOut {
		GlobalUserService.EventQueue.Add(UserServiceEvent{Type: UserServiceEventTypeLogout, UserId: user.UserId})
	}
	for _, user := range loggedIn {
		GlobalUserService.EventQueue.Add(UserServiceEvent{Type: UserServiceEventTypeLogin, UserId: user.UserId})
	}
}
