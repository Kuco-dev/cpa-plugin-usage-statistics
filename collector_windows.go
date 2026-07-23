//go:build windows

package main

import (
	"os"
)

// sysFileIdentity returns an empty string on Windows; the collector falls
// back to name-based identity. Rotation on Windows typically replaces the
// file path, and truncation is still detected via size shrink.
func sysFileIdentity(_ os.FileInfo) string {
	return ""
}
