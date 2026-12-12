package input

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/elokore/glfw/v3.4/glfw"
)

// linuxGamepadMapping is the SDL mapping of a pad driven by a standard Linux
// gamepad driver (xpad, xpadneo, hid-playstation); GLFW orders buttons and axes
// by evdev code, so BTN_SOUTH.. and ABS_X, ABS_Y, ABS_Z (L2), ABS_RX, ABS_RY, ABS_RZ (R2) land here.
const linuxGamepadMapping = "a:b0,b:b1,x:b2,y:b3,leftshoulder:b4,rightshoulder:b5,back:b6,start:b7,guide:b8," +
	"leftstick:b9,rightstick:b10,leftx:a0,lefty:a1,lefttrigger:a2,rightx:a3,righty:a4,righttrigger:a5," +
	"dpup:h0.1,dpright:h0.2,dpdown:h0.4,dpleft:h0.8,platform:Linux,"

// SetupGamepadMappings maps gamepads missing from the controller database,
// now and whenever one connects; call it on the main thread after glfw.Init.
func SetupGamepadMappings() {
	if runtime.GOOS != "linux" {
		return
	}
	for joystick := glfw.Joystick1; joystick <= glfw.JoystickLast; joystick++ {
		mapUnknownGamepad(joystick)
	}
	glfw.SetJoystickCallback(func(joystick glfw.Joystick, event glfw.PeripheralEvent) {
		if event == glfw.Connected {
			mapUnknownGamepad(joystick)
		}
	})
}

// mapUnknownGamepad gives an unmapped joystick shaped like a gamepad the standard Linux gamepad mapping.
func mapUnknownGamepad(joystick glfw.Joystick) {
	if !joystick.Present() || joystick.IsGamepad() {
		return
	}

	// Sticks and triggers, the face, shoulder, menu and stick buttons, and a D-pad hat.
	if len(joystick.GetAxes()) < 6 || len(joystick.GetButtons()) < 11 || len(joystick.GetHats()) < 1 {
		return
	}
	name := strings.ReplaceAll(joystick.GetName(), ",", " ")
	mapping := fmt.Sprintf("%s,%s,%s", joystick.GetGUID(), name, linuxGamepadMapping)
	glfw.UpdateGamepadMappings(mapping)
}
