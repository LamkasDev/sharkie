package config

import "testing"

// TestNormalizePlayersMigratesInputMode checks an old config gains four slots with its input mode in slot 1.
func TestNormalizePlayersMigratesInputMode(t *testing.T) {
	c := &Config{InputMode: "controller"}
	c.normalizePlayers()
	if len(c.Players) != MaxPlayers || c.InputMode != "" {
		t.Fatalf("players = %d, input mode = %q", len(c.Players), c.InputMode)
	}
	if !c.Players[0].Enabled || c.Players[0].Device != PlayerDeviceController {
		t.Fatalf("slot 1 = %+v", c.Players[0])
	}
	if c.Players[1].Enabled || c.Players[1].Device != PlayerDeviceNone || c.Players[1].Name != "sharkie2" {
		t.Fatalf("slot 2 = %+v", c.Players[1])
	}
}
