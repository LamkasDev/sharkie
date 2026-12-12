package pad

import (
	"github.com/LamkasDev/sharkie/cmd/app"
	"github.com/LamkasDev/sharkie/cmd/input"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/ime"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/pad"
)

// PlayerDevice is the pad of a local player slot, read through the slot's
// current device and bindings, so settings changes apply to open handles.
type PlayerDevice struct {
	Slot int

	// heldAfterIme keeps a keyboard pad neutral after the IME text box closes
	// until every key is released, so the submitting Enter never reaches the game.
	heldAfterIme bool
}

// Read fills a pad sample from the slot's device.
func (d *PlayerDevice) Read(data *PadData) {
	window := app.GlobalApplication.Window
	input.Read(d.Slot, window, data)
	if !input.IsKeyboard(d.Slot) {
		return
	}

	// Keys typed into the IME text box belong to it, not to the pad.
	if ime.GlobalImeDevice.IsTextEntryActive() || (d.heldAfterIme && padInputPressed(data)) {
		d.heldAfterIme = true
		data.Buttons = 0
		data.LeftStick.X, data.LeftStick.Y = 128, 128
		data.RightStick.X, data.RightStick.Y = 128, 128
		data.AnalogButtons.L2, data.AnalogButtons.R2 = 0, 0

		return
	}
	d.heldAfterIme = false
}

// padInputPressed reports whether any button or stick moved the pad state.
func padInputPressed(data *PadData) bool {
	return data.Buttons != 0 ||
		data.LeftStick.X != 128 || data.LeftStick.Y != 128 ||
		data.RightStick.X != 128 || data.RightStick.Y != 128
}

// padStickDeadZone approximates a DualShock 4's reported stick dead zone.
const padStickDeadZone = 13

// GetControllerInformation describes a standard local pad, connected when the slot has a device.
func (d *PlayerDevice) GetControllerInformation(info *PadControllerInformation) {
	info.Connected = input.Connected(d.Slot)
	info.ConnectedCount = 0
	if info.Connected {
		info.ConnectedCount = 1
	}
	info.ConnectionType = 0 // Local
	info.DeviceClass = 0    // Standard

	// Real pads report a nonzero dead zone and games divide by the axis
	// magnitude once it exceeds that; the host stick
	// mapping applies its own dead zone, so this only needs to be nonzero.
	info.StickInfo.DeadZoneLeft = padStickDeadZone
	info.StickInfo.DeadZoneRight = padStickDeadZone
	info.TouchPadInfo.ResolutionX = 1920
	info.TouchPadInfo.ResolutionY = 900
	info.TouchPadInfo.PixelDensity = 44.0
}
