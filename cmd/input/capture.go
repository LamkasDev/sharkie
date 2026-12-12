package input

import "github.com/elokore/glfw/v3.4/glfw"

// Capture waits for a newly pressed key or gamepad button, for rebinding.
// Inputs already held when it starts are ignored until released.
type Capture struct {
	heldKeys    map[glfw.Key]bool
	heldButtons map[glfw.GamepadButton]bool
}

// NewCapture starts a capture, remembering what is held right now.
func NewCapture(window *glfw.Window) *Capture {
	capture := &Capture{heldKeys: map[glfw.Key]bool{}, heldButtons: map[glfw.GamepadButton]bool{}}
	for key := range keyNames {
		capture.heldKeys[key] = window.GetKey(key) == glfw.Press
	}
	states := gamepadStates()
	for button := range gamepadButtonNames {
		capture.heldButtons[button] = gamepadButtonHeld(states, button)
	}

	return capture
}

// Key returns the name of a key pressed since the capture started or "".
func (capture *Capture) Key(window *glfw.Window) string {
	for key, name := range keyNames {
		pressed := window.GetKey(key) == glfw.Press
		if pressed && !capture.heldKeys[key] {
			return name
		}
		capture.heldKeys[key] = pressed
	}

	return ""
}

// GamepadButton returns the name of a button pressed on any gamepad since the capture started or "".
func (capture *Capture) GamepadButton() string {
	states := gamepadStates()
	for button, name := range gamepadButtonNames {
		pressed := gamepadButtonHeld(states, button)
		if pressed && !capture.heldButtons[button] {
			return name
		}
		capture.heldButtons[button] = pressed
	}

	return ""
}

// gamepadStates reads every connected gamepad once.
func gamepadStates() []*glfw.GamepadState {
	var states []*glfw.GamepadState
	for _, gamepad := range Gamepads() {
		if state := gamepad.Joystick.GetGamepadState(); state != nil {
			states = append(states, state)
		}
	}

	return states
}

// gamepadButtonHeld reports whether a button is held on any of the gamepads.
func gamepadButtonHeld(states []*glfw.GamepadState, button glfw.GamepadButton) bool {
	for _, state := range states {
		if state.Buttons[button] == glfw.Press {
			return true
		}
	}

	return false
}
