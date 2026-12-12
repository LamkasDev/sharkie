package input

import (
	"sync/atomic"
	"time"

	"github.com/elokore/glfw/v3.4/glfw"

	"github.com/LamkasDev/sharkie/cmd/config"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/pad"
)

// player is a slot's settings compiled for reading pads.
type player struct {
	enabled        bool
	device         string
	controllerGuid string
	keys           []glfw.Key           // per Actions entry; KeyUnknown when unbound
	buttons        []glfw.GamepadButton // per Actions entry; -1 when unbound
}

// players holds the compiled slots; Apply swaps it, so pad reads never see a half-edited config.
var players atomic.Pointer[[config.MaxPlayers]player]

// Apply compiles the player slots for pad reads; call it after changing them.
func Apply(configs []config.PlayerConfig) {
	var compiled [config.MaxPlayers]player
	for i := range compiled {
		if i >= len(configs) {
			break
		}
		cfg := &configs[i]
		compiled[i] = player{
			enabled:        cfg.Enabled,
			device:         cfg.Device,
			controllerGuid: cfg.ControllerGuid,
			keys:           make([]glfw.Key, len(Actions)),
			buttons:        make([]glfw.GamepadButton, len(Actions)),
		}
		for a := range Actions {
			compiled[i].keys[a], _ = keyByName(KeyBinding(cfg, &Actions[a]))
			compiled[i].buttons[a] = -1
			if button, ok := gamepadButtonByName(ControllerBinding(cfg, &Actions[a])); ok && Actions[a].ControllerBindable() {
				compiled[i].buttons[a] = button
			}
		}
	}
	players.Store(&compiled)
}

// KeyBinding returns the name of the key bound to an action or "" if none.
func KeyBinding(cfg *config.PlayerConfig, action *Action) string {
	if name, ok := cfg.KeyboardBindings[action.Name]; ok {
		return name
	}

	return KeyName(action.defaultKey)
}

// ControllerBinding returns the name of the gamepad button bound to an action or "" if none.
func ControllerBinding(cfg *config.PlayerConfig, action *Action) string {
	if name, ok := cfg.ControllerBindings[action.Name]; ok {
		return name
	}
	if !action.ControllerBindable() {
		return ""
	}

	return GamepadButtonName(action.defaultButton)
}

// Gamepad is a connected host gamepad.
type Gamepad struct {
	Joystick glfw.Joystick
	Name     string
	Guid     string
}

// Gamepads lists the connected gamepads, in joystick order.
func Gamepads() []Gamepad {
	var gamepads []Gamepad
	for joystick := glfw.Joystick1; joystick <= glfw.JoystickLast; joystick++ {
		if joystick.Present() && joystick.IsGamepad() {
			gamepads = append(gamepads, Gamepad{Joystick: joystick, Name: joystick.GetName(), Guid: joystick.GetGUID()})
		}
	}

	return gamepads
}

// assignmentTtl is how long a gamepad assignment is reused, so pad reads don't enumerate joysticks every call.
const assignmentTtl = 500 * time.Millisecond

// assignment is which gamepad drives each slot, for one compiled config.
type assignment struct {
	players   *[config.MaxPlayers]player
	at        time.Time
	joysticks [config.MaxPlayers]glfw.Joystick // -1 when the slot has no gamepad
}

var assignments atomic.Pointer[assignment]

// slotGamepad finds the gamepad driving a slot, reassigning gamepads when the config changed or the last assignment expired.
func slotGamepad(compiled *[config.MaxPlayers]player, slot int) (glfw.Joystick, bool) {
	current := assignments.Load()
	if current == nil || current.players != compiled || time.Since(current.at) > assignmentTtl {
		current = assignGamepads(compiled)
		assignments.Store(current)
	}
	joystick := current.joysticks[slot]

	return joystick, joystick >= 0
}

// assignGamepads gives pinned slots their gamepad, then hands the remaining
// gamepads to unpinned controller slots in slot order.
func assignGamepads(compiled *[config.MaxPlayers]player) *assignment {
	result := &assignment{players: compiled, at: time.Now()}
	for i := range result.joysticks {
		result.joysticks[i] = -1
	}
	gamepads := Gamepads()
	used := make([]bool, len(gamepads))
	for i := range compiled {
		p := &compiled[i]
		if !p.enabled || p.device != config.PlayerDeviceController || p.controllerGuid == "" {
			continue
		}
		for g, gamepad := range gamepads {
			if !used[g] && gamepad.Guid == p.controllerGuid {
				result.joysticks[i], used[g] = gamepad.Joystick, true
				break
			}
		}
	}

	// Unpinned slots take whatever is left.
	next := 0
	for i := range compiled {
		p := &compiled[i]
		if !p.enabled || p.device != config.PlayerDeviceController || p.controllerGuid != "" {
			continue
		}
		for next < len(gamepads) && used[next] {
			next++
		}
		if next < len(gamepads) {
			result.joysticks[i], used[next] = gamepads[next].Joystick, true
		}
	}

	return result
}

// Read fills a pad sample for a player slot (0-based); a slot without a
// usable device reports a disconnected pad. The keyboard is read from window.
func Read(slot int, window *glfw.Window, data *PadData) {
	compiled := players.Load()
	if compiled == nil || slot < 0 || slot >= config.MaxPlayers {
		return
	}
	p := &compiled[slot]
	switch {
	case !p.enabled:
		return
	case p.device == config.PlayerDeviceKeyboard && window != nil:
		readKeyboard(p, window, data)
	case p.device == config.PlayerDeviceController:
		if joystick, ok := slotGamepad(compiled, slot); ok {
			readGamepad(p, joystick, data)
		}
	}
}

// IsKeyboard reports whether a slot is driven by the keyboard.
func IsKeyboard(slot int) bool {
	compiled := players.Load()

	return compiled != nil && slot >= 0 && slot < config.MaxPlayers && compiled[slot].enabled && compiled[slot].device == config.PlayerDeviceKeyboard
}

// readKeyboard maps pressed keys onto a pad; triggers report full travel.
func readKeyboard(p *player, window *glfw.Window, data *PadData) {
	data.Connected = true
	data.ConnectedCount = 1
	for a := range Actions {
		key := p.keys[a]
		if key == glfw.KeyUnknown || window.GetKey(key) != glfw.Press {
			continue
		}
		action := &Actions[a]
		data.Buttons |= action.button
		switch action.button {
		case PadButtonL2:
			data.AnalogButtons.L2 = 255
		case PadButtonR2:
			data.AnalogButtons.R2 = 255
		}
		pushStick(action.stick, data)
	}
}

// pushStick moves a stick fully in a direction, keeping the first of two opposing keys.
func pushStick(direction stickDirection, data *PadData) {
	switch direction {
	case stickLeftUp:
		pushAxis(&data.LeftStick.Y, 0)
	case stickLeftDown:
		pushAxis(&data.LeftStick.Y, 255)
	case stickLeftLeft:
		pushAxis(&data.LeftStick.X, 0)
	case stickLeftRight:
		pushAxis(&data.LeftStick.X, 255)
	case stickRightUp:
		pushAxis(&data.RightStick.Y, 0)
	case stickRightDown:
		pushAxis(&data.RightStick.Y, 255)
	case stickRightLeft:
		pushAxis(&data.RightStick.X, 0)
	case stickRightRight:
		pushAxis(&data.RightStick.X, 255)
	}
}

// pushAxis sets a centered axis to value.
func pushAxis(axis *uint8, value uint8) {
	if *axis == 128 {
		*axis = value
	}
}

// readGamepad maps a gamepad onto a pad: sticks and triggers from its axes, buttons per the bindings.
func readGamepad(p *player, joystick glfw.Joystick, data *PadData) {
	state := joystick.GetGamepadState()
	if state == nil {
		return
	}
	data.Connected = true
	data.ConnectedCount = 1

	// Axes run from -1 to 1.
	data.LeftStick.X = axisToByte(state.Axes[glfw.AxisLeftX])
	data.LeftStick.Y = axisToByte(state.Axes[glfw.AxisLeftY])
	data.RightStick.X = axisToByte(state.Axes[glfw.AxisRightX])
	data.RightStick.Y = axisToByte(state.Axes[glfw.AxisRightY])
	data.AnalogButtons.L2 = axisToByte(state.Axes[glfw.AxisLeftTrigger])
	data.AnalogButtons.R2 = axisToByte(state.Axes[glfw.AxisRightTrigger])
	if data.AnalogButtons.L2 > 0 {
		data.Buttons |= PadButtonL2
	}
	if data.AnalogButtons.R2 > 0 {
		data.Buttons |= PadButtonR2
	}

	for a := range Actions {
		button := p.buttons[a]
		if button >= 0 && state.Buttons[button] == glfw.Press {
			data.Buttons |= Actions[a].button
		}
	}
}

// axisToByte converts a -1..1 axis to the pad's 0..255 range.
func axisToByte(value float32) uint8 {
	return uint8((value + 1.0) * 127.5)
}

// Connected reports whether a slot currently has a usable device.
func Connected(slot int) bool {
	compiled := players.Load()
	if compiled == nil || slot < 0 || slot >= config.MaxPlayers || !compiled[slot].enabled {
		return false
	}
	switch compiled[slot].device {
	case config.PlayerDeviceKeyboard:
		return true
	case config.PlayerDeviceController:
		_, ok := slotGamepad(compiled, slot)
		return ok
	}

	return false
}

// SetKeyBinding binds an action to a key by name ("" unbinds), storing only differences from the default.
func SetKeyBinding(cfg *config.PlayerConfig, action *Action, name string) {
	cfg.KeyboardBindings = setBinding(cfg.KeyboardBindings, action.Name, name, KeyName(action.defaultKey))
}

// SetControllerBinding binds an action to a gamepad button by name ("" unbinds), storing only differences from the default.
func SetControllerBinding(cfg *config.PlayerConfig, action *Action, name string) {
	defaultName := ""
	if action.ControllerBindable() {
		defaultName = GamepadButtonName(action.defaultButton)
	}
	cfg.ControllerBindings = setBinding(cfg.ControllerBindings, action.Name, name, defaultName)
}

// setBinding records an override in bindings, dropping it when it matches the default.
func setBinding(bindings map[string]string, action string, name string, defaultName string) map[string]string {
	if name == defaultName {
		delete(bindings, action)
		return bindings
	}
	if bindings == nil {
		bindings = map[string]string{}
	}
	bindings[action] = name

	return bindings
}
