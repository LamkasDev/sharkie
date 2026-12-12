package bootstrap

import (
	"github.com/LamkasDev/sharkie/cmd/config"
	"github.com/LamkasDev/sharkie/cmd/input"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/user_service"
)

// ApplyPlayerSettings applies the configured player slots; pads pick up new
// devices and bindings, and a running game sees enabled or disabled slots log in or out.
func ApplyPlayerSettings() {
	input.Apply(config.GlobalConfig.Players)
	user_service.SyncPlayers(config.GlobalConfig.Players)
}
