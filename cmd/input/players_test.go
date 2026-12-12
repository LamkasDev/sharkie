package input

import (
	"testing"

	"github.com/elokore/glfw/v3.4/glfw"

	"github.com/LamkasDev/sharkie/cmd/config"
)

// TestApplyBindings checks defaults, overrides and unbinding compile to the right keys and buttons.
func TestApplyBindings(t *testing.T) {
	players := config.NewDefaultPlayers()
	players[0].KeyboardBindings = map[string]string{"cross": "Space", "circle": ""}
	players[0].ControllerBindings = map[string]string{"cross": "B", "l2": "A"}
	Apply(players)
	compiled := players0()

	for i, action := range Actions {
		switch action.Name {
		case "cross":
			if compiled.keys[i] != glfw.KeySpace || compiled.buttons[i] != glfw.ButtonB {
				t.Errorf("cross = %v, %v", compiled.keys[i], compiled.buttons[i])
			}
		case "circle":
			if compiled.keys[i] != glfw.KeyUnknown || compiled.buttons[i] != glfw.ButtonB {
				t.Errorf("circle = %v, %v", compiled.keys[i], compiled.buttons[i])
			}
		case "l2":
			if compiled.keys[i] != glfw.Key2 || compiled.buttons[i] != -1 {
				t.Errorf("l2 = %v, %v", compiled.keys[i], compiled.buttons[i])
			}
		case "left_stick_up":
			if compiled.keys[i] != glfw.KeyW {
				t.Errorf("left_stick_up = %v", compiled.keys[i])
			}
		}
	}
}

// players0 returns the compiled slot 1.
func players0() *player {
	return &players.Load()[0]
}
