// Package input maps host keyboards and gamepads onto the local players' pads.
package input

import (
	"github.com/elokore/glfw/v3.4/glfw"

	. "github.com/LamkasDev/sharkie/cmd/lib_structs/pad"
)

// stickDirection says which way an action pushes a stick, for keyboard bindings.
type stickDirection int

const (
	stickNone stickDirection = iota
	stickLeftUp
	stickLeftDown
	stickLeftLeft
	stickLeftRight
	stickRightUp
	stickRightDown
	stickRightLeft
	stickRightRight
)

// Action is one pad input that can be bound to a key or gamepad button.
type Action struct {
	// Name identifies the action in the config; Label is shown in settings.
	Name  string
	Label string

	button uint32
	stick  stickDirection

	// defaultKey and defaultButton are the built-in bindings; the button is
	// -1 for actions a gamepad drives through its axes (sticks, triggers).
	defaultKey    glfw.Key
	defaultButton glfw.GamepadButton
}

// ControllerBindable reports whether the action is a digital gamepad button.
func (action *Action) ControllerBindable() bool {
	return action.defaultButton >= 0
}

// Actions lists every bindable pad input, in settings order.
var Actions = []Action{
	{Name: "cross", Label: "Cross", button: PadButtonCross, defaultKey: glfw.KeyEnter, defaultButton: glfw.ButtonA},
	{Name: "circle", Label: "Circle", button: PadButtonCircle, defaultKey: glfw.KeyEscape, defaultButton: glfw.ButtonB},
	{Name: "square", Label: "Square", button: PadButtonSquare, defaultKey: glfw.KeyQ, defaultButton: glfw.ButtonX},
	{Name: "triangle", Label: "Triangle", button: PadButtonTriangle, defaultKey: glfw.KeyE, defaultButton: glfw.ButtonY},
	{Name: "up", Label: "D-Pad Up", button: PadButtonUp, defaultKey: glfw.KeyUp, defaultButton: glfw.ButtonDpadUp},
	{Name: "down", Label: "D-Pad Down", button: PadButtonDown, defaultKey: glfw.KeyDown, defaultButton: glfw.ButtonDpadDown},
	{Name: "left", Label: "D-Pad Left", button: PadButtonLeft, defaultKey: glfw.KeyLeft, defaultButton: glfw.ButtonDpadLeft},
	{Name: "right", Label: "D-Pad Right", button: PadButtonRight, defaultKey: glfw.KeyRight, defaultButton: glfw.ButtonDpadRight},
	{Name: "l1", Label: "L1", button: PadButtonL1, defaultKey: glfw.Key1, defaultButton: glfw.ButtonLeftBumper},
	{Name: "r1", Label: "R1", button: PadButtonR1, defaultKey: glfw.Key3, defaultButton: glfw.ButtonRightBumper},
	{Name: "l2", Label: "L2", button: PadButtonL2, defaultKey: glfw.Key2, defaultButton: -1},
	{Name: "r2", Label: "R2", button: PadButtonR2, defaultKey: glfw.Key4, defaultButton: -1},
	{Name: "l3", Label: "L3", button: PadButtonL3, defaultKey: glfw.KeyF, defaultButton: glfw.ButtonLeftThumb},
	{Name: "r3", Label: "R3", button: PadButtonR3, defaultKey: glfw.KeyH, defaultButton: glfw.ButtonRightThumb},
	{Name: "options", Label: "Options", button: PadButtonOptions, defaultKey: glfw.KeyTab, defaultButton: glfw.ButtonStart},
	{Name: "touchpad", Label: "Touchpad", button: PadButtonTouchPad, defaultKey: glfw.KeyBackspace, defaultButton: glfw.ButtonBack},
	{Name: "left_stick_up", Label: "Left Stick Up", stick: stickLeftUp, defaultKey: glfw.KeyW, defaultButton: -1},
	{Name: "left_stick_down", Label: "Left Stick Down", stick: stickLeftDown, defaultKey: glfw.KeyS, defaultButton: -1},
	{Name: "left_stick_left", Label: "Left Stick Left", stick: stickLeftLeft, defaultKey: glfw.KeyA, defaultButton: -1},
	{Name: "left_stick_right", Label: "Left Stick Right", stick: stickLeftRight, defaultKey: glfw.KeyD, defaultButton: -1},
	{Name: "right_stick_up", Label: "Right Stick Up", stick: stickRightUp, defaultKey: glfw.KeyI, defaultButton: -1},
	{Name: "right_stick_down", Label: "Right Stick Down", stick: stickRightDown, defaultKey: glfw.KeyK, defaultButton: -1},
	{Name: "right_stick_left", Label: "Right Stick Left", stick: stickRightLeft, defaultKey: glfw.KeyJ, defaultButton: -1},
	{Name: "right_stick_right", Label: "Right Stick Right", stick: stickRightRight, defaultKey: glfw.KeyL, defaultButton: -1},
}

// KeyName returns the config name of a key or "" if it cannot be bound.
func KeyName(key glfw.Key) string {
	return keyNames[key]
}

// GamepadButtonName returns the config name of a gamepad button or "" if it cannot be bound.
func GamepadButtonName(button glfw.GamepadButton) string {
	return gamepadButtonNames[button]
}

// keyByName finds a key by its config name.
func keyByName(name string) (glfw.Key, bool) {
	for key, keyName := range keyNames {
		if keyName == name {
			return key, true
		}
	}

	return glfw.KeyUnknown, false
}

// gamepadButtonByName finds a gamepad button by its config name.
func gamepadButtonByName(name string) (glfw.GamepadButton, bool) {
	for button, buttonName := range gamepadButtonNames {
		if buttonName == name {
			return button, true
		}
	}

	return -1, false
}
