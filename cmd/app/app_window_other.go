//go:build !windows

package app

import "github.com/elokore/glfw/v3.4/glfw"

// applyPlatformWindowStyle leaves window decorations to the desktop environment.
func applyPlatformWindowStyle(window *glfw.Window) {}
