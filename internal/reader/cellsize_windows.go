//go:build windows

package reader

// terminalCellSize is unavailable on Windows; the renderer falls back to an
// assumed cell aspect ratio.
func terminalCellSize() (int, int) { return 0, 0 }
