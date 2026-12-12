package config

import "fmt"

// MaxPlayers is how many local player slots there are, matching the
// console's limit of logged-in users.
const MaxPlayers = 4

const (
	PlayerDeviceNone       = "none"       // PlayerDeviceNone leaves the slot's pad disconnected.
	PlayerDeviceKeyboard   = "keyboard"   // PlayerDeviceKeyboard drives the slot's pad from the keyboard.
	PlayerDeviceController = "controller" // PlayerDeviceController drives the slot's pad from a gamepad.
)

// PlayerConfig is one local player slot. Enabled slots are logged-in users;
// slot 1 is always enabled, being the user the game starts with.
type PlayerConfig struct {
	Enabled bool   `json:"enabled"`
	Name    string `json:"name"`
	Device  string `json:"device"` // PlayerDeviceNone, PlayerDeviceKeyboard or PlayerDeviceController

	// ControllerGuid pins a specific gamepad; empty takes the next gamepad
	// not used by an earlier slot.
	ControllerGuid string `json:"controller_guid,omitempty"`
	ControllerName string `json:"controller_name,omitempty"`

	// Bindings override the default mapping, from pad input name to key or gamepad button name.
	KeyboardBindings   map[string]string `json:"keyboard_bindings,omitempty"`
	ControllerBindings map[string]string `json:"controller_bindings,omitempty"`
}

// NewDefaultPlayers returns slot 1 on the keyboard and the others disconnected.
func NewDefaultPlayers() []PlayerConfig {
	players := make([]PlayerConfig, MaxPlayers)
	for i := range players {
		players[i] = PlayerConfig{Name: defaultPlayerName(i), Device: PlayerDeviceNone}
	}
	players[0].Enabled = true
	players[0].Device = PlayerDeviceKeyboard

	return players
}

// defaultPlayerName names slot i (0-based).
func defaultPlayerName(i int) string {
	if i == 0 {
		return "sharkie"
	}

	return fmt.Sprintf("sharkie%d", i+1)
}

// normalizePlayers fills in missing slots and fields, migrating the old
// single input mode into slot 1.
func (c *Config) normalizePlayers() {
	if len(c.Players) == 0 {
		c.Players = NewDefaultPlayers()
		if c.InputMode == PlayerDeviceController {
			c.Players[0].Device = PlayerDeviceController
		}
	}
	c.InputMode = ""
	for len(c.Players) < MaxPlayers {
		c.Players = append(c.Players, PlayerConfig{Name: defaultPlayerName(len(c.Players)), Device: PlayerDeviceNone})
	}
	c.Players = c.Players[:MaxPlayers]
	for i := range c.Players {
		player := &c.Players[i]
		if player.Name == "" {
			player.Name = defaultPlayerName(i)
		}
		switch player.Device {
		case PlayerDeviceNone, PlayerDeviceKeyboard, PlayerDeviceController:
		default:
			player.Device = PlayerDeviceNone
		}
	}
	c.Players[0].Enabled = true
}
