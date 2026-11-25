//go:build windows

package structs

// isHostRangeMapped is not implemented on Windows yet, so guest mappings keep
// their previous behaviour there.
func isHostRangeMapped(address, size uintptr) bool {
	_ = address
	_ = size

	return false
}
